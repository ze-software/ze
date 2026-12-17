# Spec: show-rib-8-isis

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | isis |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-1-command-providers` (the provider registry and the partition merging this provider registers into), `spec-show-rib-2-plugin-declaration` (provider forwarding, hidden-RPC direct-call refusal, canonical-line authorization), `spec-show-rib-3-sysrib` (`show rib` open to providers, its shared keys and views, the canonical `route-family` and `route-protocol` kinds, the D-3 row rules) |
| Phase | 3/3 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-17 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 8 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. This child changes the IS-IS plugin and every user of its route command: it registers the `isis` protocol provider on `show rib`, so `show rib isis` (sugar for `show rib | limit protocol isis`, umbrella D-1) answers IS-IS's computed routes in the unified envelope with flat rows, canonical families (`ipv4/unicast`, `ipv6/unicast`) and IS-IS fields under `attributes` (D-3, D-4), and it deletes `show isis route` together with its IS-IS-private `isis-route-family` value kind. Under Ruling 2 (no backward compatibility: the `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed: "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move") the deleted `show isis route` gets Ze's ordinary refusal of an unknown word under `show isis`, and nothing recognises or names it (D-5). Under Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release") no authorization-profile migration is carried. The child converts, in the same work, every user the repository carries of `show isis route` and of the IS-IS rows it reshapes: the interop checkers, the netlab diagnostic, the routing fixture, the published command paths, the command census, tests, comments and docs (`ai/META-DECISIONS.md`, "Ze is pre-release").

The child also carries one small fix the forked provider test (AC-7) needs (`ai/META-DECISIONS.md`, "How agents work": a small problem found while working is fixed in the work in hand). Boot's data-plane writer judgement counted only the plugins config roots auto-load, so `bus { endpoint isis { internal isis; } }`, in-process or `process separate`, started IS-IS without `fib-kernel` and so without `rib` (sysrib): its routes reached no kernel table and `show rib isis` was refused, because `show rib`'s declarations belong to `rib`. Boot now counts every compiled-in plugin the config declares as a producer that will run, as reload and the offline `| implied` evaluation already did, and `ze doctor` judges the same set (`docs/architecture/plugin/plugin-system.md`, the data-plane writer paragraph); a foreign `external { run }` program counts as none (AC-13).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`.
  -> Constraint: a plugin can run in another process ("A plugin can run in another process"), so the `isis` provider is reached through the dispatcher's forwarding to its hidden RPC, never a plain Go call.
  -> Constraint: a compile tag is a boundary: `sysrib` and `command` never import the IS-IS plugin; the `isis` provider and the `isis` protocol name exist only in a build that links it, which fills both registries from its own `init()`.
- [ ] `internal/plugins/isis/README.md` - the plugin owns the `show isis` handlers; it does not program the FIB.
- [ ] `docs/architecture/isis/README.md` - `isis-9-spf-rib.md` (SPF and route install) and `isis-13-cli-diag-interop.md` (IS-IS show commands) are the pages this child's change makes wrong.
- [ ] `docs/architecture/api/commands.md` - "Design decisions".
  -> Decision: the type of a `| limit` key belongs to the command's key (2026-12-10); on `show rib` the `family` key's type is the canonical registered family (D-4), so the IS-IS route-family type goes with `show isis route`.
  -> Constraint: no backward compatibility to former command spellings (2026-12-13): `show isis route` gets the ordinary refusal and no message names it.
  -> Constraint: `| limit` is pre-processing before views (2026-12-12).
- [ ] `plan/release/features/spec-show-rib-0-umbrella.md` - D-1 to D-8, I-1 to I-6.
  -> Decision: the provider is keyed by the protocol's `redistevents` name (`isis`) and declares its supported canonical families and one hidden RPC (D-2).
  -> Decision: every row answer is the D-3 envelope with flat rows; protocol fields under `attributes`.
  -> Constraint: the deleted spelling is an ordinary word (D-5); no fallback or forwarder from it (I-5).

**Key insights:**
- `show isis route` already answers a named `{"routes": [...]}` object (the original spec called it a bare array; `showRoute` in `internal/plugins/isis/show_views.go` says otherwise), but its rows carry shorthand families (`ipv4`, `ipv6`), nest the equal-cost next hops in a `next-hops` list, and sit beside no envelope counts. The provider answer reshapes those rows into the D-3 envelope.
- IS-IS's only `| limit` key today is `family`, so the provider declares no extra key: the shared canonical `family` key, narrowed to the declared supported families, replaces it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/isis/cmd_show.go` - `init()` registers builtin RPC proxies for every `show isis*` and `clear isis*` command, among them `ze-isis:show-route` (`forwardShowRoute`, plugin command `cmdShowRoute` = `show isis route`); `forwardToISIS` forwards each to the engine through `Dispatcher.ForwardToPlugin` with no word.
- [ ] `internal/plugins/isis/show_views.go` - `executeCommand` dispatches `cmdShowRoute` to `showRoute`, which answers `{"routes": [...]}` built from `routeSnapshot()` (IPv4) and `routeSnapshotV6()` (IPv6) through `routeRowWithFamily`; `isisRouteRow` carries `prefix`, `family` (`familyIPv4`/`familyIPv6`, which `circuits.go` defines as `ipv4`/`ipv6`), `metric`, `level`, `up-down`, `external`, `external-metric`, `internal-metric` and `next-hops`, a list of `spf.RouteSnapshotHop`. `| status` adds `routes-total`, `routes-ipv4`, `routes-ipv6`, `routes-l1`, `routes-l2` beside the rows; `| summary` answers those counts alone. Every one of these counts counts routes, one per computed route (a prefix at a level), never next hops.
- [ ] `internal/plugins/isis/spf/route.go` - `RouteSnapshotHop` carries `next-hop`, `interface` (omitted when empty) and `unsupported` (omitted when false); `Snapshot` fills `next-hop` with `nh.Addr.String()`, so a hop with a zero address renders as `invalid IP`.
- [ ] `internal/plugins/isis/spf_wiring.go` - `ResolveNextHop` (IPv4) and `ResolveNextHopV6` return `spf.NextHop{Unsupported: true}`, with a zero address and no interface, when an Up adjacency exists that cannot forward the family; that hop is the `unsupported` row of today's answer. `spf.BuildRoutes` (`internal/plugins/isis/spf/route.go`) keeps one winning route per prefix of each family and merges the next hops of equal-preference, equal-cost candidates into it (`mergeEqual`), an unsupported hop never joining a forwarding set. In `internal/plugins/isis/show_views.go`, `parseISISRouteFamilyFilter` converts `| limit family` values already judged by the `isis-route-family` kind (`route_family_kind.go`, `routeFamilySpellings`). The bare `show isis` overview carries `routes-ipv4` and `routes-ipv6` counts, which this child keeps.
- [ ] `internal/core/redistevents/registry.go` - `ProtocolNames` answers the names registered at the moment of the call (registration runs in `init()`); `ProtocolIDOf` looks one up. `isis` is registered by the IS-IS plugin, so it is the provider's key (D-2) and absent from a build without it.

**Behavior to preserve:**
- Every fact `show isis route` answers today (every computed IS-IS route of both families, each field of each row, each equal-cost next hop, and the `| status` / `| summary` counts) stays answerable through `show rib isis`, with no loss of information.
- Every other `show isis` subject (`show isis`, `neighbor`, `database`, `interface`, `hostname`, `spf-log`) and `clear isis*` keep their paths and answers, the overview's route counts included.

**Behavior to change:**
- `show rib isis` and `show rib | limit protocol isis` dispatch to the `isis` provider and answer the D-3 envelope with canonical `family` values, the core fields at top level and IS-IS fields under `attributes`.
- `show rib isis | limit family <canonical>` narrows to that family; shorthand (`ipv4`, `ipv6`) and the hyphen form (`ipv4-unicast`) are refused by the shared key's value kind (D-4, commands.md 2026-12-13).
- `show isis route` is deleted with its builtin RPC, its YANG node, its command and pipe declarations and the `isis-route-family` kind; `route` after `show isis` gets the ordinary unknown-word refusal (D-5).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| IS-IS route command | `internal/plugins/isis/cmd_show.go` `forwardShowRoute` (`ze-isis:show-route`), `internal/plugins/isis/show_views.go` `showRoute`, `isisRouteRow`, `routeRowWithFamily` | Serves IS-IS computed routes, shorthand families, nested `next-hops`, `\| status` and `\| summary` counts | Replaces: the `show isis route` builtin, YANG node and declarations are deleted first, then the provider's hidden RPC answers the same snapshots in the D-3 envelope (`ai/rules/no-layering.md`, I-5) |
| IS-IS route-family value kind | `internal/plugins/isis/route_family_kind.go` `valueKindRouteFamily` (`isis-route-family`), `routeFamilySpellings`; `show_views.go` `parseISISRouteFamilyFilter` | Judges `show isis route \| limit family` values, shorthand and hyphen forms included | Replaced by the shared canonical `route-family` kind of `show rib` (child 3) narrowed to the provider's supported families (D-4); the IS-IS kind and its spellings table are deleted |
| Plugin command proxies | `internal/plugins/isis/cmd_show.go` `forwardToISIS`, `pluginserver.Dispatcher.ForwardToPlugin` | Forward each `show isis*` command to the engine process, in-process or forked | Extends: the provider's hidden RPC is reached by child 2's provider forwarding through the same `ForwardToPlugin`, so it works forked |
| Protocol provider registry | Child 1 (`spec-show-rib-1-command-providers`), keyed by `(command, protocol)` | Does not exist until child 1 lands | Extends: the IS-IS plugin registers one provider `(show rib, isis, hidden RPC, supported families ipv4/unicast and ipv6/unicast)` from its own `init()` |
| Redistribution protocol registry | `internal/core/redistevents/registry.go` `ProtocolNames`, `ProtocolIDOf` | IS-IS registers `isis` from its `init()` | Extends: the provider is keyed by that registered name, so a build without the IS-IS plugin has neither the name nor the provider (I-2) |
| Unified route payload and nested attribute lookup | `docs/architecture/api/commands.md` (2026-11-24 row) | BGP nests path attributes under `attributes`; IS-IS rows are flat with IS-IS fields beside route facts | Extends to IS-IS: the provider emits the D-3 envelope with IS-IS fields under `attributes` |
| Retired spellings | (none) | No retired-spelling or deprecated-alias mechanism remains in the tree | Does not apply (Ruling 2): `show isis route` is deleted, not retired |
| Data-plane writer judgement | `internal/component/plugin/registry/dataplane_writer.go` `JudgeDataPlaneWriter`; `internal/component/plugin/server/startup_autoload.go` `Server.appendDataPlaneWriterWithReason`, `Server.configuredCompiledPlugins` (an error ends the boot through `Server.refuseBootAutoLoad`); reload's `Server.judgeReloadWriters`; the offline `appendOfflineDataPlaneWriter`; `ze doctor`'s `plugin-dataplane-writer` (`internal/component/plugin/doctor/check_dataplane_writer.go` `dataPlaneWriterRows`) | Adds the writer of the configured data plane (`fib-kernel`, and with it its hard dependency `rib`) when a plugin that will run declares `NeedsDataPlane` and no `ProgramsFIB` plugin is chosen; reload and the offline `\| implied` evaluation already counted explicit compiled endpoints as producers | Extends: boot now counts the configured compiled endpoints as producers, as reload, `\| implied` and doctor do (AC-13) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The provider is reached only through forwarding to its hidden RPC; AC-7 proves the forked answer equals the in-process one |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init` claims every discovered device by default" | agrees | AC-13 changes only which plugins boot starts for a route producer; `ze init` and device discovery are untouched |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init --confirm` takes only an explicit answer" | agrees | AC-13 adds no prompt and changes no `ze init` answer |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "no `request interface` mutation command (`migrate`, `up`, `down`, `mtu`, `mac`) or `MigrateInterface` RPC exists" | agrees | AC-13 adds no command or RPC; the writer it starts follows the configuration |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The token-position rule for operational commands stays unchanged." | agrees | AC-13 adds no command or token; `show rib isis` keeps the grammar the rest of this child gives it |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/plugin/server` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | AC-13 reads no configuration path by name: BGP EPE is a producer through its registration's `NeedsDataPlane`, wherever its block sits |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/plugins/isis` | "the store is keyed by (family, prefix) and carries no table" | agrees | Every IS-IS path enters this store, which holds only main-table routes, so `table` is `default` on every `show rib isis` row (AC-1) |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/plugins/isis` | "external plugin which may need what the RIB need are out of scope ATM" | agrees | The provider answers only `ipv4/unicast` and `ipv6/unicast`, families the daemon itself implements and the IS-IS plugin is built from the same commit with; it introduces no family only an external plugin knows, and forked IS-IS (AC-7) is the same compiled plugin |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | The IS-IS plugin fills the provider registry and `redistevents` from its own `init()`; a build without it answers that `isis` is not a registered protocol (AC-11) |
| `docs/architecture/plugin/plugin-system.md` | Startup phases and callbacks | `internal/component/plugin/server` | "producer that will run, in-process or `process separate`, so boot's config-path" | agrees | AC-13: an explicit `bus { endpoint isis { internal isis; } }`, in-process or `process separate`, is counted in the config-path phase, so the writer and `rib` start before IS-IS and `show rib isis` answers; a foreign `external { run }` program named like a producer counts as none |
| `docs/architecture/doctor-and-health-checks.md` | Plugin lifecycle checks | `internal/component/plugin/doctor` | "a foreign `external { run }` program is none of them" | agrees | AC-13: `plugin-dataplane-writer` judges, through `registry.JudgeDataPlaneWriter`, the auto-load set plus the compiled-in plugin blocks, the producers boot counts, and judges a foreign program named like a producer as none |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/isis` | "Every engine operation names the message it carries" | agrees | The hidden RPC is a command the dispatcher forwards; no engine operation or plugin-identity authorization changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/isis` | "Engine-to-plugin event delivery never drops events" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/isis` | "a plugin that only an optional dependency edge loads" | agrees | The provider registers with the plugin and adds no dependency edge. AC-13 changes which plugins boot starts for an explicit IS-IS endpoint: the data-plane writer is loaded by the data-plane reason and `rib` as the writer's hard dependency, never by an optional edge, so with the written `bus` endpoint block both stay fail-closed as this row requires |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/isis` | "mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | No grant is added or used |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No configuration or data-plane change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "by one verdict that is the same at each" | agrees | No configuration verdict changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "The VPP firewall verifier, not a YANG annotation" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Every data-plane selector names the plane it programs" | agrees | No data-plane selector change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No BGP egress change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No export-chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No filter-chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "use standard last-write-wins folding" | agrees | No next-hop folding change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No policy next-hop change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No route origination change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "is published through one queryable implied-filter seam" | agrees | No filter member is inserted |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | A command registration changes, and AC-13 changes the start path of an explicit IS-IS endpoint: the data-plane writer and `rib` now start before it. The row holds through the 2026-11-29 row that narrows it: the FIB, the RIB and the IGPs are essential services, so a writer the build cannot provide refuses the boot (`Server.refuseBootAutoLoad`) as it already does for an `isis { }` block, and no additional service is made to stop the start |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "is superseded for the start: ze starts, that feature stays off" | agrees | No start-time verdict changes |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | IS-IS stays an essential service. With an explicit IS-IS endpoint the data-plane writer (`fib-kernel` on a Linux host) and `rib`, both essential, now start in the config-path phase before IS-IS (AC-13), as they already did for an `isis { }` block; their boot failures go through the existing handling (`Server.refuseBootAutoLoad` for an unresolvable writer or dependency), and no new failure path is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | The IS-IS `mandatory` entry is unchanged |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "ze keeps only the management plane running" | agrees | No failure-mode change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Keep existing plugin failure handling." | agrees | Plugin failure handling is untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "reaches the peers without the reactor lock `r.mu`" | agrees | No BGP reactor change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | No BGP peer change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "An accepted configuration commit retries every BGP neighbour" | agrees | No BGP peer change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | IS-IS's Loc-RIB install and its LDP-decoratable declaration are unchanged; the provider only reads the SPF snapshots |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | `show rib isis` is authorized by these profiles on its canonical line (child 2, D-8) |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "A BGP prefix-list entry may name an address group" | agrees | No policy change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "a command path names the subject and stops" | agrees | IS-IS routes stop being their own `show isis route` subject and become the `isis` scope of `show rib`, selected by `\| limit protocol isis` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "A command may replace the generic implementation of any operation that works on its data with its own" | agrees | The provider answers the forwarded `\| limit` stages and the forwarded views of `show rib` in the data format of the generic; `\| status` and `\| summary` are not forwarded: `show rib` declares neither, so they are generic pipes that run over the provider's answer wherever the line's residual chain runs (Deviations); handing the query to the provider is child 1's departure from this row (umbrella "Documents departed from") |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "reserve storage for its restart marker" | agrees | No restart path changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | The envelope's counts render above the IS-IS rows |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No BGP command changes here |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "no `request interface` command" | agrees | No interface command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Each operational subject owns one rich, logically nested data tree" | agrees | IS-IS routes join the one `show rib` subject instead of a separate route sub-table under `show isis` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | `show rib isis \| status` and `\| summary` keep IS-IS's counts (AC-5); narrowing is `\| limit` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "fits the terminal horizontally" | agrees | Rendering is untouched; the rows are a flat list |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Identity-keyed maps no longer exist" | agrees | The answer is a list of rows carrying `prefix`, `family` and `protocol` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Carry both fields with distinct meanings on all five commands" | agrees | No BGP peer row changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Uniform route payload shape and pipe lookup" | agrees | IS-IS fields go under `attributes` and the generic pipes reach them (AC-1, AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show isis route` and its `family` default selector are deleted together; the provider adds no command, and `show rib`'s selector is child 3's |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Ze runs that view: the dispatcher rewrites the line into the pipe form" | agrees | The provider declares no view; `show rib isis \| status` is the generic `\| status`, run over the provider's answer |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "A word left over after a command's declared grammar" | agrees | Once `show isis route` is deleted, `route` after `show isis` is refused by this rule with its ordinary fix (AC-8) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "on `show rib` the canonical registered family, narrowed to the selected provider's supported families" | agrees | IS-IS's `family` is the `family` key of `show rib isis`, judged by the canonical registered family narrowed to IS-IS's supported `ipv4/unicast` and `ipv6/unicast` (D-4, AC-3); this child deletes `show isis route` and its `isis-route-family` kind. The row's former `show isis route` examples were reworded to this text by 533a40acb3, the page edit D-7 owes for the departure Thomas approved with this design ("Documents departed from" below) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "the `family` key of `show rib` takes the canonical registered family narrowed to the selected provider's supported families" | agrees | The IS-IS shorthand `ipv4`/`ipv6` accepted by `isis-route-family` goes: `show rib isis \| limit family ipv4` is refused with the canonical fix, Tab offering the supported families (AC-3). The row's former sentence on "the `family` keys of `show isis route`" was reworded to this text by 533a40acb3, the page edit D-7 owes for the departure Thomas approved with this design ("Documents departed from" below); the `show bgp rib` wording is child 4's |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | `show isis route` gets the ordinary refusal and no message, help or doc names it (AC-8, AC-9) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "A command may not register a view" | agrees | The provider registers no view, so no view-child clash is possible |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "A configured object whose name is the word of a child command" | agrees | No child command word is added; deleting `route` under `show isis` hides no configured object |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | `\| limit longest-match` keeps that meaning on IS-IS rows (AC-4); the selector on `show rib` is child 3's |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "it narrows the command's own data, in the daemon or the plugin, before the command answers" | agrees | The provider narrows the SPF snapshots by the forwarded `\| limit` stages before it answers |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "The BGP peers are their own subject, `show bgp peer`" | agrees | No BGP command changes here |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "`show bgp peer` answers the peer rows themselves" | agrees | No BGP command changes here |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No BGP command changes here |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "gains one count, `routes-received`" | agrees | No BGP command changes here |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "names the configured peer in `name`, not `peer`, as the peer rows do" | agrees | No BGP command changes here |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/bgp` | "For Codex CLI, use the in-process adapter and verified reads" | agrees | No hook or agent tooling changes |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab/bgp` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The converted IS-IS checkers change the command they send and the rows they read, not the kernel capabilities their scenarios declare |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab/bgp` | "End the historical 4.2 api-flow comparison" | agrees | No ExaBGP api-flow comparison changes |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/le/interoplab/bgp` | "Repair the scoped VPN helper startup race in spec #4" | agrees | No VPN helper changes |
| `docs/architecture/route-selection.md` | Design decisions | `internal/le/interoplab/bgp` | "The BGP RIB resolves next hops against directly connected networks" | agrees | No next-hop resolution changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/le/interoplab/bgp` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "places an inline `# implied: ...` comment on the same line" | agrees | No implied display changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant changes; the provider's hidden RPC is a command of the IS-IS plugin |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus destination changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "A `receive > from` list limits who may address a participant" | agrees | No bus admission changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "A send and a receive allow-list of message names" | agrees | No allow-list changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "compile into one filter per participant" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "The bus does not arbitrate between participants" | agrees | No arbitration is added on the bus; provider collisions are child 1's registry refusals |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "One display shows every registered default beside what the operator wrote" | agrees | No bus display changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "An origin NLRI that carries an explicit `path-information`" | agrees | No BGP rail changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "The dissemination role graph is compiled once per input generation" | agrees | No role graph changes |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/test/fixture` | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/test/fixture` | "The RIB owes no order between different prefixes it sends together" | agrees | The converted routing fixture asserts IS-IS rows by content, not by an order between prefixes |
| `docs/architecture/resolve.md` | Design decisions | `internal/test/fixture` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "Login form + session cookie (matching the web UI)" | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No looking-glass API changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | The looking glass sends no IS-IS command; `show rib isis` is authorized on its canonical line (child 2) |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "is sent to the login page and returned to the page it asked for after login" | agrees | No login redirect changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No authentication mode changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No looking-glass transport changes |
| `docs/architecture/web-interface.md` | Design decisions | `internal/test/fixture` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No RFC 8522 API changes |
| `docs/features/dns-resolver.md` | Design decisions | `internal/test/fixture` | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/test/fixture` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/test/fixture` | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | No certificate selection changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/test/fixture` | "A certificate that cannot be presented never stops ze from starting" | agrees | No certificate handling changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/test/fixture` | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | No RFC 8522 API changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/test/fixture` | "Start interfaces first, then configured SSH independently of BGP" | agrees | No start order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/test/fixture` | "Start eligible routing protocols in ascending order of configured `rib distance`" | agrees | IS-IS's start order relative to the other routing protocols is unchanged; AC-13 only starts the data-plane writer and `rib`, which are not routing protocols, before an explicit IS-IS endpoint |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/test/fixture` | "Start configured SSH without waiting for VPP firewall programming" | agrees | No SSH start changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/test/fixture` | "Stagger eligible routing protocol starts by one second" | agrees | No start timing changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/test/fixture` | "govern configuration apply order on boot, recovery and live commits" | agrees | No apply order changes |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/test/fixture` | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | No BGP apply order changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/test/fixture` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | No fleet listener changes |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/test/fixture` | "Allow first provisioning and later edits from the device" | agrees | No fleet configuration changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/test/fixture` | "For a declared device that has never connected" | agrees | No fleet alarm changes |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | `internal/test/fixture` | "When Ze does not believe the host has enough resources for VPP to remain stable" | agrees | No VPP changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/test/fixture` | "Static policy groups hold values without per-entry expiry" | agrees | No firewall changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/test/fixture` | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | No firewall changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/test/fixture` | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | No firewall changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/test/fixture` | "restrict each `dynamic` address group to at most one firewall table" | agrees | No firewall changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/test/fixture` | "Preserve learned `dynamic` group entries and remaining timeouts" | agrees | No firewall changes |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/test/fixture` | "Replace `firewall domain-group` with an address group" | agrees | No address-group changes |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/test/fixture` | "Move the bounded change log for sourced address groups" | agrees | No address-group changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/test/fixture` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | No config parsing changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/test/fixture` | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No ExaBGP changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/test/fixture` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No ExaBGP changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/test/fixture` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No ExaBGP changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/test/fixture` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No ExaBGP changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/test/fixture` | "ExaBGP wrapper endpoints request `base64`" | agrees | No ExaBGP changes |
| `docs/architecture/meta/role.md` | Design decisions | `internal/test/fixture` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No BGP role changes |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/test/fixture` | "Configuration restore uses the active saved filter records in an existing backup" | agrees | No storage changes |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/test/fixture` | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | No storage changes |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/test/fixture` | "Keep the BGP graceful-restart marker beside the database" | agrees | No storage changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/test/fixture` | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers" | agrees | No graceful-restart changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/test/fixture` | "Preserve LLGR_STALE on every further advertisement" | agrees | No graceful-restart changes |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/test/fixture` | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard communities" | agrees | No graceful-restart changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/test/fixture` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | No BGP reaction changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/test/fixture` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No BGP reaction changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/test/fixture` | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | No BGP reaction changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/test/fixture` | "A peer's link scope is published by the watch fan-out" | agrees | No BGP reaction changes |
| `docs/architecture/update-building.md` | Design decisions | `internal/test/fixture` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No UPDATE building changes |
| `docs/architecture/update-building.md` | Design decisions | `internal/test/fixture` | "A condition-flip rebuild of a direct row (`refeed-local`)" | agrees | No UPDATE building changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/test/fixture` | "The short form at the edge of the tree is a screen display only" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/test/fixture` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/test/fixture` | "A validation hint whose line is the line that opens a context" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/test/fixture` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config syntax changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/test/fixture` | "`ze config edit -f` refuses a config name the folder's store holds" | agrees | No config editor changes |
| `docs/contributing/running-commands.md` | Design decisions | `internal/test/fixture` | "keeps its temp dirs in one directory on the drive that holds the per-user cache" | agrees | No tooling temp-dir changes |
| `docs/contributing/running-commands.md` | Design decisions | `internal/test/fixture` | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry" | agrees | No cache trim changes |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/test/fixture` | "A Ze release is named YY.WW.DR" | agrees | No release naming changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/test/fixture` | "D-1, a VPP API loss with the process alive, is resolved by the VPP lifecycle rules" | agrees | No PPPoE or VPP changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/test/fixture` | "When Ze adopts the VPP, retained owners are read back by exact identity" | agrees | No PPPoE or VPP changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/test/fixture` | "a reconnect to the same pidfd-proven process whose full readback matches (option C) keeps the sessions" | agrees | No PPPoE or VPP changes |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `internal/test/fixture` | "D-1 (a VPP API loss with the process alive) resolves on the VPP lifecycle's two recovery forms" | agrees | No PPPoE or VPP changes |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/test/fixture` | "The automatic update is for Linux only" | agrees | No update changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/test/fixture` | "completes its value from that declaration" | agrees | Tab after `show rib isis \| limit family` offers the canonical families the narrowed key type accepts, enumerated from the registry its check reads (AC-3); the deleted `isis-route-family` kind offered shorthand values no longer accepted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "we should use/store the hash of the yang we pre-compiled" | agrees | The deleted and added IS-IS command YANG regenerates through the existing hashed cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "The interactive CLI and config editor follow shell key conventions" | agrees | No editor key changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "The settings a client gives feature X" | agrees | No config leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "The adoption offer is by identity (account and origin)" | agrees | No session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "Adopting requires the `config set` permission" | agrees | No session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "Only the sessions of the same user and the same origin are offered" | agrees | No session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "The config editor's session verbs are verb first" | agrees | No session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "WireGuard, whose socket the kernel holds" | agrees | No WireGuard changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "may stand alone in any address list" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named-definition changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "An address group names each source of its members by the form of its entries" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "A list may name a defined empty group alongside other members" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No group naming changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "is refused even beside usable literals or groups" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "Equal-length matches on both service lists deny access" | agrees | No service list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "A management access change that would lock out the committing session" | agrees | No management access changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No policy pruning changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "An address group has at most one membership source" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No address-group changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/test/fixture` | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No address-group changes |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "Credit what ships" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "Each credit carries name, version, licence, copyright holder and the why sentence" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "The curated list stays `website/data/dependencies.json`" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "The appliance image's own contents are a spec of their own" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "The router's web interface gets no dedicated page" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "The commands are spelled `ze thanks` and `ze thanks licence`" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "The traffic-usage plugin is Ze's own code" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "The root certificate data inside `golang.org/x/crypto/x509roots/fallback`" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "Where upstream does not state all of a licence" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "What the licence is matters more than who holds the copyright" | agrees | No credits change |
| `docs/architecture/third-party-credits.md` | Design decisions | `internal/le/site` | "`NOTICE` carries no per-work attribution" | agrees | No credits change |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/le/site` | "The proposed alarm defaults apply together" | agrees | No fleet changes |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/le/site` | "End the old occurrence" | agrees | No fleet changes |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/le/site` | "show its toast to an authorized viewer of the affected device" | agrees | No fleet changes |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/le/site` | "Leave unstarted devices on their prior version" | agrees | No fleet changes |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/le/site` | "The post-release device page offers the same authorized alarm rows" | agrees | No fleet changes |
| `docs/architecture/fleet-interface.md` | Design decisions | `internal/le/site` | "Do not build the fleet interface in ze by default" | agrees | No fleet build changes |
| `docs/architecture/third_party/unkernel.md` | Design decisions | `internal/le/site` | "a stripped arm64 archive that only the router lab downloads" | agrees | No nightly archive or router-lab change: this child's only `internal/le/site` content is the published command paths snapshot, which it keeps unchanged |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line on any command surface: `show rib isis`, `show rib | limit protocol isis`, `show rib isis | limit family ipv6/unicast`, `show rib isis | limit longest-match 192.0.2.1 | json`, `show rib isis | status`.
- The IS-IS plugin's `init()` registering its provider on `show rib`.

### Transformation Path
1. **Registration.** The IS-IS plugin registers the `isis` provider: command `show rib`, protocol `isis` (its `redistevents` name), its hidden RPC, no extra `| limit` key, no extra view, supported families `ipv4/unicast` and `ipv6/unicast`.
2. **Tail judgment** (child 1). `show rib isis` rewrites to `show rib | limit protocol isis` through `SelectByFirstAccepting` (child 3).
3. **Partition** (child 1). `| limit family` is judged by the canonical family kind narrowed to the provider's supported families.
4. **Authorization and dispatch** (child 2). The canonical line is authorized, then forwarded to the IS-IS hidden RPC.
5. **Answer** (this child). The hidden RPC reads `routeSnapshot()` and `routeSnapshotV6()`, applies the forwarded `| limit` stages (the shared keys `family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table`) and the forwarded views `show rib` declares (`best`, `hidden`, `ecmp`, `totals`, `histogram`; child 1 C-3: the stages of the merged set travel to the provider, less the one that selected it, `Dispatcher.forwardToProvider`), and answers the D-3 envelope: one flat row per equal-cost next hop of each computed route (child 3 E-1), `protocol` `isis`, canonical `family`, `prefix`, `next-hop`, `interface`, `metric`; `ecmp-paths` the route's equal-cost next-hop count, an integer of at least 2, on every row of a route with two or more next hops, and JSON null on the row of a single-next-hop route, never `0`, `1` or a list (E-1); `selected` true on every row, each member of an equal-cost set included, because `spf.BuildRoutes` keeps one winning entry per prefix and merges the next hops of equal-preference, equal-cost candidates into it (`mergeEqual`), so every row is a path IS-IS chose (E-2; cross-protocol arbitration is reported only by bare `show rib`); `hidden` false and `hidden-reason` null, because IS-IS hides no path it computed (E-1; the Loc-RIB import gate's verdict is bare `show rib`'s answer, as in child 7); `distance` JSON null (E-1), because the Loc-RIB ranks a path at the distance declared for its protocol and discards a producer's value (`internal/core/rib/locrib/candidate.go`, `AdminDistance`); `table` `"default"`, because the Loc-RIB holds only main-table routes (`docs/architecture/rib/unified-locrib.md`, "The decisions", the paragraph opening "The sources."); the `table` value reaches IS-IS already judged by the `routing-table` kind in the daemon (child 3 E-3), so `default` keeps every row and any other resolved table keeps none; `level`, `up-down`, `external`, `external-metric`, `internal-metric` and the hop's `unsupported` under `attributes`. On a row for an `unsupported` hop, `next-hop` and `interface` are JSON null, never `invalid IP` or an empty string. A core field IS-IS holds no value for is JSON null, never a zero or an empty string, so every provider's rows carry the same keys (child 3's D-3 row rule, `ai/rules/principles.md`). Residual generic pipes are never forwarded; they run over the provider's answer wherever the line's residual chain runs (in `Dispatcher.Dispatch` for a caller that renders nothing, or in the surface that renders the chain itself, the CLI, an SSH exec channel, the web surface or the editor, `CommandContext.RendersResidualChain`), while the forwarding itself happens in the daemon on every path: `| status` and `| summary` (which `show rib` does not declare, so they read the envelope's top-level counters, the four IS-IS counters included), and `| where`, `| sort`, `| count` and the formats over `routes`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine -> IS-IS plugin, provider dispatch | `Dispatcher.ForwardToPlugin` to the IS-IS hidden RPC, in-process or forked | No |

### Changed-Wire Census

**Search evidence:** on 2026-12-14, `git grep -l 'show isis route'` over the tree outside `plan/learned`, `plan/journal` and `plan/records`: 42 files, and `git grep isis-route-family`. Positive control: `internal/plugins/isis/cmd_show.go` (`cmdShowRoute`). The route rows were followed through their type, `isisRouteRow` in `internal/plugins/isis/show_views.go`, whose only producer is `routeRowWithFamily`; their readers are the callers that send the command. Readers outside the repository: API clients (REST, gRPC, MCP) and operators typing the command.

| Wire | Role (writer / reader) | Carrier (file + symbol, or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|------------------------------------------|-----------------|----------------------------------------|
| show isis route command path | writer | `internal/plugins/isis/cmd_show.go` `cmdShowRoute`, `forwardShowRoute`; `internal/plugins/isis/yang/ze-isis-cmd.yang` (`show isis route` node); `internal/plugins/isis/show_views.go` `executeCommand` (`cmdShowRoute` arm) | Registers and serves the command | Deleted; `route` under `show isis` becomes an ordinary unknown word (D-5) |
| show isis route command path | reader | `internal/plugins/isis/isis_stage4_test.go` | Asserts the command, its `\| limit family` and `show isis route ipv6` | Converted to the provider (AC-1 to AC-6) and to AC-8 |
| show isis route command path | reader | `internal/plugins/isis/spf/computer.go` `Snapshot`, `internal/plugins/isis/spf/install.go`, `internal/plugins/isis/spf/route.go` `RouteSnapshotEntry`, `internal/plugins/isis/spf_wiring.go` `routeSnapshot` (comments) | Comments name the view they serve | Reworded to `show rib isis` (`ai/rules/stale-comments.md`) |
| show isis route command path | reader | `test/isis/isis-show.ci`, `test/isis/isis-ipv6.ci`, `test/isis/isis-route-install.ci`, `test/ui/show-view-word-and-family.ci` | Send the command | Converted by script to `show rib isis ...` with canonical families (I-3) |
| show isis route command path | reader | `test/interop/scenarios/isis-import-policy-frr/README.md`, `test/interop/scenarios/isis-redist-frr/README.md`, `test/interop/scenarios/isis-max-metric-frr/ze.conf` (comment) | Name the command | Converted to `show rib isis` (I-3) |
| show isis route command path | reader | `docs/architecture/api/commands.md` (2026-12-10 rows), `docs/architecture/isis/isis-9-spf-rib.md`, `docs/architecture/testing/interop.md`, `docs/functional-tests.md`, `docs/guide/cli.md`, `docs/guide/command-catalogue.md`, `docs/guide/command-reference.md`, `docs/guide/isis.md`, `docs/research/isis-implementation-guide.md`, `features/is-is.md`, `website/data/command-equivalents.json`, `website/use-cases/igp-edge/index.md` | Document or show the command | Reworded to `show rib isis` with canonical families (D-7, I-3) |
| show isis route command path | reader | `internal/le/site/testdata/published-command-paths.txt` (`show isis route`, `show isis route ipv6`) | Testdata of published command paths | Kept: a historical snapshot of the 395 command paths gh-pages HEAD 2fa8fa2ad published, which `TestTheCommandSurfacesClaimOnlyPublishedRoutes` (`internal/le/site/equivalents_test.go`) reads and which stays pinned at that commit (the `internal/le/site` tests' header comments); it sends nothing and recognises nothing (Deviations) |
| show isis route command path | reader | `internal/le/interoplab/bgp/check_isis.go`, `check_isis_narrow.go`, `check_drain.go`, `check_import_policy.go`, `check_import_policy_reload.go`, `check_import_policy_placement_test.go`; `internal/le/test/netlab/live_diagnostics.go`, `live_state_diagnostics_test.go`; `internal/test/fixture/routing_fixture.go` | Send the command | Converted to `show rib isis ...` with canonical families in this child's work (AC-12) |
| show isis route command path | reader | Operators and API clients (REST, gRPC, MCP) outside the repository | Type or send the command | None kept (Ruling 3: no users); they meet the ordinary refusal |
| IS-IS route rows | writer | `internal/plugins/isis/show_views.go` `showRoute`, `isisRouteRow`, `routeRowWithFamily` | `{"routes": [...]}` with `ipv4`/`ipv6` families and nested `next-hops` | Replaced by the provider's D-3 rows; the old row type is deleted |
| IS-IS route rows | reader | `internal/plugins/isis/isis_stage4_test.go`; `test/isis/isis-show.ci`, `test/isis/isis-ipv6.ci`, `test/isis/isis-route-install.ci` | Assert row fields and families | Converted to the D-3 keys and canonical families (I-3) |
| IS-IS route rows | reader | `internal/le/interoplab/bgp/check_isis.go`, `check_isis_narrow.go`; `internal/le/test/netlab/live_diagnostics.go`; `internal/test/fixture/routing_fixture.go` | Read the rows of the command they send | Converted to the D-3 keys, canonical families and one row per equal-cost next hop in this child's work (AC-12) |
| isis-route-family value kind | writer | `internal/plugins/isis/route_family_kind.go` `valueKindRouteFamily`, `routeFamilySpellings` | Registers the kind and its spellings | Deleted; the shared canonical kind judges `show rib \| limit family` (D-4) |
| isis-route-family value kind | reader | `internal/plugins/isis/show_views.go` `parseISISRouteFamilyFilter`, `unjudgedRouteFamily`; `internal/plugins/isis/route_family_kind_test.go` | Convert judged values; test the kind | Deleted with the kind |
| isis-route-family value kind | reader | `internal/component/command/registrywalk/census_kinds_test.go` (row `show isis route`, key `family`, kind `isis-route-family`) | Census of declared key kinds | The row is removed with the command and the kind, in this child's work (AC-12) |

### Integration Points
- The provider registry of child 1 (registration from the IS-IS plugin's `init()`).
- Child 2's provider forwarding and hidden-RPC refusal.
- Child 3's shared `show rib` keys, views, canonical `route-family` kind and the D-3 row rules (`selected`, `ecmp-paths`).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every `show rib isis` line passes tail judgment, partition, canonical authorization and the dispatcher (children 1 and 2) |
| No unintended coupling (components stay isolated) | Yes | Only the IS-IS plugin names `isis`; `sysrib` and `command` stay protocol-free (I-1) |
| No duplicated functionality (extends existing, does not recreate) | Yes | The provider reads the same SPF snapshots `showRoute` reads; `show isis route` is deleted, not kept beside it |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Control-plane command answer only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | The IS-IS plugin registers its own provider; a build without it has none |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | No core list gains `isis`; completion and partition read the provider registry (child 1) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Every field of `isisRouteRow` maps to a D-3 core field or to `attributes` | `internal/plugins/isis/show_views.go` `isisRouteRow` | A fact would be lost | AC-1 JSON assertions against each field | confirmed |
| A-2 | IS-IS computes routes for `ipv4/unicast` and `ipv6/unicast` only | `showRoute` reads only `routeSnapshot()` and `routeSnapshotV6()` | The supported-family declaration would refuse a family IS-IS answers | AC-2, AC-3 | confirmed |
| A-3 | Child 3's row rule fixes one flat row per equal-cost next hop; `ecmp-paths` an integer of at least 2 on every row of an equal-cost route and JSON null on a single-next-hop row, never `0`, `1` or a list; per-member metadata under `attributes`; `distance` JSON null on an `isis` provider row; `selected` true on every member of the set IS-IS chose; `hidden` false with `hidden-reason` null; and JSON null for any other core field the provider has no value for | `plan/release/features/spec-show-rib-3-sysrib.md` E-1 (rows, keys, `ecmp-paths`, `distance`) and E-2 (`selected` on a provider row); child 7's row mapping applies the same rule to OSPF | The IS-IS rows would differ from `sysrib`'s and OSPF's for the same route | AC-1 | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A test, fixture or doc still names `show isis route` | Red `./le test isis` or the AC-9 grep | Script conversion (I-3) |
| R-2 | The provider applies a forwarded shared `\| limit` key differently from `sysrib` | AC-4 assertions | Each shared key is asserted on IS-IS rows with the inputs child 3 uses |
| R-3 | A converted interop checker or netlab diagnostic reads a key the D-3 row renamed (`family` value, flattened `next-hops`) | Red IS-IS interop scenario or netlab diagnostic test | AC-12 converts each reader to the D-3 keys; the scenarios that run the converted checkers are on the owed run list |
| R-4 | `\| status` or `\| summary` over IS-IS loses the per-level counts | AC-5 | AC-5 asserts `routes-l1` and `routes-l2` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | IS-IS route inspection from every command surface, the IS-IS functional tests, the interoplab IS-IS checks, the netlab diagnostic and the routing fixture. No IS-IS wire, SPF, LSDB or Loc-RIB change |
| How is it reverted? | Revert of this child's implementation commit; no persisted state changes |
| Who else touches this path? | Children 1, 2, 3 (mechanisms); every sender and reader of `show isis route` and its rows is converted by this child (AC-12), and no other child converts any |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib isis`, `show rib isis \| limit family ipv6/unicast` on the CLI | -> | selector, partition, forwarding, IS-IS provider hidden RPC | `test/isis/show-rib-isis-provider.ci` |
| `show rib isis` with the IS-IS plugin forked | -> | forwarding over RPC to the IS-IS hidden RPC | `test/isis/show-rib-isis-provider-forked.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show rib isis` and `show rib \| limit protocol isis` with IS-IS routes for IPv4 and IPv6, one of them with two equal-cost next hops | Both answer identically (D-1): `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}`; one flat row per equal-cost next hop with `protocol` `isis`, canonical `family` (`ipv4/unicast`, `ipv6/unicast`), `prefix`, `next-hop`, `interface`, `metric`, `ecmp-paths` 2 on each of the two rows of the route with two equal-cost next hops and JSON null (never `0` or `1`) on every single-next-hop row, `selected` true on every row, each of the two equal-cost rows included (every row is a path IS-IS chose; E-2), `hidden` false and `hidden-reason` JSON null on every row, `distance` JSON null and `table` `"default"` at top level, and `level`, `up-down`, `external`, `external-metric`, `internal-metric`, `unsupported` under `attributes` with today's values; every D-3 core key is present on every row, a core field IS-IS holds no value for being JSON null, never a zero or an empty string. One route whose hop is `unsupported` (an Up adjacency that cannot forward the family) answers a row with `attributes.unsupported` true and `next-hop` and `interface` JSON null, never `invalid IP` or `""` | None |
| AC-2 | `show rib isis \| limit family ipv6/unicast`, `show rib isis \| limit family ipv4/unicast` | Only rows of that family | None |
| AC-3 | `show rib isis \| limit family ipv6`, `show rib isis \| limit family ipv6-unicast`, and a registered family IS-IS does not support | Refused before dispatch by the `family` key's value kind narrowed to the provider's supported families, with a problem, a why and a fix naming the canonical spelling (`ipv6/unicast`) or the supported families; Tab after `show rib isis \| limit family` offers `ipv4/unicast` and `ipv6/unicast` | None |
| AC-4 | `show rib isis \| limit longest-match <ip>`, `\| limit exact <cidr>`, `\| limit covering <ip>`, `\| limit longer <cidr>`, `\| limit prefix <frag>`, `\| limit next-hop <ip>` over IS-IS routes; `show rib isis \| limit table default`, `show rib isis \| limit table blue` with a routing table `blue` configured, `show rib isis \| limit table nosuch` with no table of that name | Each of the first six returns the IS-IS rows the key selects, with the meaning the key has on bare `show rib` (child 3); `table default` keeps every IS-IS row; `table blue`, a valid routing table no IS-IS route sits in, answers the D-3 envelope with no row (`routes` empty, every counter 0); `table nosuch` is refused by the `routing-table` kind with a problem, a why and a fix, never answered with no rows (child 3 E-3) | None |
| AC-5 | `show rib isis \| status`, `show rib isis \| summary` | `\| status` and `\| summary` are the generic views, run over the provider's answer wherever the line's residual chain runs: `show rib` declares neither (child 3 C-2(a)), so neither is a stage of the merged set and neither is forwarded to the provider, which would refuse an operation `show rib` does not declare (Deviations); the provider declares neither view. They answer as child 3 fixes them (its C-2), reading the envelope's top-level counters, with the envelope counters child 3 E-5 defines: `routes-total` the row count (one per equal-cost next hop), `prefixes-total` the count of distinct `(family, prefix)` pairs, `routes-selected` the count of rows with `selected` true. Beside them they carry every count today's `show isis route \| status` / `\| summary` carry, each in the unit it counts today: `routes-ipv4`, `routes-ipv6`, `routes-l1` and `routes-l2` count routes (computed IS-IS routes), never rows or next hops: each route counts once in the per-family count of its family and once in the per-level count of its one level, whatever the number of its rows. Today's `routes-total` (routes) stays answerable as `prefixes-total`, because `spf.BuildRoutes` keeps one winning route per prefix of each family. A test with one IPv4 level-2 route over two equal-cost next hops (one route has one family and one level, because equal preference in `preferenceRank` means the same level) asserts `prefixes-total` 1, `routes-total` 2, `routes-selected` 2, `routes-ipv4` 1, `routes-ipv6` 0, `routes-l2` 1 and `routes-l1` 0 | None |
| AC-6 | `show rib isis \| where attributes.level == l2`, `\| sort metric`, `\| count` | Generic pipes run over `routes`, the nested `attributes` lookup included | None |
| AC-7 | The IS-IS plugin runs forked | `show rib isis` returns JSON identical to in-process mode | None |
| AC-8 | `show isis route`, `show isis route \| limit family ipv6`, `show isis route ipv6` | Refused with the ordinary refusal any unknown word gets under `show isis`; the message names no replacement and no deleted spelling (D-5, I-6). `show isis`, `show isis neighbor`, `database`, `interface`, `hostname`, `spf-log` answer as before | None |
| AC-9 | `git grep` for `show isis route` and `isis-route-family` over the tree | No line in the IS-IS plugin, its YANG, help, tests, fixtures or docs sends, documents or recognises either; the `docs/architecture/api/commands.md` 2026-12-10 rows' `show isis route` examples are reworded (D-7) | Literals in the AC-8 tests (`cmd_show_test.go` `TestShowISISRouteIsUnknownWord`, the removed list of `isis_stage4_test.go`); history records, among them the revision descriptions on lines 19 and 22 of `internal/plugins/isis/yang/ze-isis-cmd.yang`; FRR's own `show isis route` command (`check_drain.go` `frrShowISISRoute`, `check_isis_narrow.go` `frr(...)`, the `isis-redist-frr` README), which is FRR's, not Ze's; the pinned published command paths snapshot of AC-12 |
| AC-10 | Operator types the IS-IS provider's hidden RPC directly | Refused by child 2's hidden-RPC refusal with the fix `show rib \| limit protocol isis`, the canonical line (child 2 D-9) | None |
| AC-11 | Build without the IS-IS plugin (`ze_isis` off) | No `isis` provider and no `isis` protocol name: `show rib isis` is refused by the `route-protocol` kind listing the registered protocols; `show rib` and `show rib \| best` still answer (I-2) | None |
| AC-12 | Every code sender and reader of `show isis route` or its rows: the interoplab checkers (`check_isis`, `check_isis_narrow`, `check_drain`, `check_import_policy`, `check_import_policy_reload`, the placement test), the netlab live diagnostic and its test, the routing fixture, the published command paths testdata, the command census row | Each sends `show rib isis ...` with canonical families and reads the D-3 rows (one row per equal-cost next hop, IS-IS fields under `attributes`); the census holds no `isis-route-family` row; the published paths list the `show rib isis` spellings and neither deleted one; the IS-IS interop scenarios those checkers drive pass, and each checker goes red when pointed at a row with the old shorthand `family` | `internal/le/site/testdata/published-command-paths.txt` keeps `show isis route` and `show isis route ipv6`: it is the pinned snapshot of what gh-pages HEAD 2fa8fa2ad published, read by `TestTheCommandSurfacesClaimOnlyPublishedRoutes`, a history record and no sender (Deviations) |
| AC-13 | An explicit bus endpoint for IS-IS (`bus { endpoint isis { internal isis; } }`), in-process or `process separate`, with no `fib { }` block; and an `external { run }` endpoint named like a compiled route producer | The explicit endpoint starts the data-plane writer (`fib-kernel` on a Linux host) and the system RIB (`rib`) before IS-IS, the writer's auto-load reason names IS-IS, and `show rib isis` answers; `ze doctor`'s `plugin-dataplane-writer` judges the same producers boot does. The foreign program starts no writer and is judged no producer | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Inspects IS-IS IPv6 routes | `show rib isis \| limit family ipv6/unicast` -> `show rib \| limit protocol isis \| limit family ipv6/unicast` -> IS-IS provider -> D-3 envelope | `test/isis/show-rib-isis-provider.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestISISProtocolProviderDeclared` | AC-3, AC-11: the provider is keyed `isis`, names a hidden RPC, declares `ipv4/unicast` and `ipv6/unicast`, no extra key or view | |
| `TestISISProviderUnifiedEnvelope` | AC-1, AC-6: envelope, one row per equal-cost next hop, `ecmp-paths` 2 on each row of the two-hop route and null on every single-next-hop row, `selected` true on every row, `hidden` false and `hidden-reason` null, canonical families, every `isisRouteRow` and `spf.RouteSnapshotHop` field at top level or under `attributes`, `distance` null and `table` `"default"` on every row, one `unsupported` hop's row with `next-hop` and `interface` null, no zero-filled core field | |
| `TestISISProviderSharedLimitKeys` | AC-2, AC-4: `family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop` over IS-IS rows; `\| limit table default` keeps every row, another valid routing table answers the empty envelope, an unknown table is refused by the `routing-table` kind | |
| `TestISISProviderStatusSummary` | AC-5: the envelope counters the generic `\| status` and `\| summary` read over the provider's answer (not forwarded stages, Deviations); `prefixes-total` counts distinct `(family, prefix)`, `routes-total` the rows, `routes-selected` the selected rows; per-family and per-level counts kept in routes | |
| `TestISISProviderAnswerTakesGenericPipes` | AC-5, AC-6: `show rib`'s generic `\| where attributes.level ==`, `\| sort metric`, `\| count`, `\| summary` and `\| status` run over the provider's answer with rows, the IS-IS counters kept | |
| Converted checker, diagnostic and census tests (`check_import_policy_placement_test.go`, `live_state_diagnostics_test.go`, `census_kinds_test.go`, the published command paths test) | AC-12: each reads `show rib isis` and the D-3 rows; no `isis-route-family` census row | |
| `TestShowISISRouteIsUnknownWord` | AC-8: `show isis route` and `show isis route ipv6` get the ordinary unknown-word refusal naming no replacement; the other `show isis` subjects still resolve | |
| `TestExplicitProducerEndpointStartsTheDataPlaneWriter`, `TestForeignExternalEndpointNamedLikeAProducerStartsNoWriter` (plugin server) | AC-13: an explicit compiled producer endpoint (in-process, `process separate`, aliased) selects the writer with its dependency in the config-path phase, ahead of the producer, its reason naming the producer; a configured writer is the FIB choice; a foreign program named like the producer selects nothing | |
| `TestDataPlaneWriterCheckFromTree`, `TestDoctorWriterRowUsesTheJudgement` (plugin doctor, extended) | AC-13: the doctor row judges an explicit compiled producer endpoint as boot does, and a foreign program named like it as none | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| (none) | This child adds no numeric input | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-isis-provider` | `test/isis/` | AC-1 to AC-6 (seq 14-18 the generic `\| summary`, `\| status`, `\| where`, `\| sort`, `\| count` over the provider's answer), AC-10, story 1; AC-8's refusal path is `TestShowISISRouteIsUnknownWord` | |
| `show-rib-isis-provider-forked` | `test/isis/` | AC-7 | |
| `isis-show`, `isis-ipv6`, `isis-route-install` (converted) | `test/isis/` | AC-9 | |
| `show-view-word-and-family` (converted) | `test/ui/` | AC-9 | |
| The functional tests that run the routing fixture (converted query and row reads) | existing locations under `test/` | AC-12 | |
| The IS-IS interop scenarios run by the converted checkers (`isis-import-policy-frr`, `isis-redist-frr`, `isis-max-metric-frr` and the other scenarios `check_isis`, `check_isis_narrow`, `check_drain` and `check_import_policy` serve) | `test/interop/scenarios/` | AC-12 | |

### Interop Tests (Scope: protocol)
No IS-IS wire behavior changes, so no new interop scenario is owed; only the operator command that displays computed routes moves. The interoplab checkers that read IS-IS routes are converted here (AC-12), so the existing scenarios that run them (the `isis-*-frr` scenarios, and the drain and import-policy scenarios whose checkers send the IS-IS command) are re-run against the converted checkers.

## Subsystems changed
- `internal/plugins/isis` - register the `isis` protocol provider on `show rib` with canonical supported families and its hidden RPC, answer the D-3 envelope with IS-IS fields under `attributes`, delete `show isis route` and the `isis-route-family` kind
- `internal/le/interoplab/bgp` - convert the IS-IS interop checkers and the drain and import-policy checkers that send `show isis route` to `show rib isis` and the D-3 rows (AC-12)
- `internal/le/test/netlab` - convert the live IS-IS route diagnostic and its test to `show rib isis` and the D-3 rows (AC-12)
- `internal/test/fixture` - convert the routing fixture's IS-IS route query to `show rib isis` and the D-3 rows (AC-12)
- `internal/le/site` - examined and left unchanged: its published command paths testdata is the pinned gh-pages 2fa8fa2ad snapshot, a history record that keeps `show isis route` and `show isis route ipv6` (AC-12 survivor, Deviations)
- `internal/component/command/registrywalk` - remove the census row of `show isis route` with its `isis-route-family` kind (AC-12)
- `internal/component/plugin/server` - boot's data-plane writer judgement counts the compiled-in plugins the config declares as producers (AC-13)
- `internal/component/plugin/doctor` - `plugin-dataplane-writer` judges the same producers boot does, and its auto-load set skips a name a plugin block declares, as boot does (AC-13)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Delete the `show isis route` node from the IS-IS command YANG; add the provider's hidden RPC in the IS-IS module |
| YANG validation constraints | N-A | No config leaf |
| YANG custom validators | N-A | No config leaf |
| CLI commands/flags | Yes | `show isis route` deleted; `show rib isis` answered by the provider |
| CLI grammar (keyword before value) | Yes | `./le cli grammar` over the changed IS-IS command tree |
| Editor autocomplete | Yes | `show rib isis \| limit family <TAB>` offers the declared supported families (the completer is child 1's) |
| Functional test for new RPC/API | Yes | `show-rib-isis-provider`, `show-rib-isis-provider-forked` |
| Pipe completeness | Yes | Every shared key, shared view and generic pipe works over IS-IS rows (AC-4 to AC-6) |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | No new runtime dependency |
| Doctor code per problem class | N-A | No new problem class |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/is-is.md` route-inspection command |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md`, `docs/guide/cli.md`, `website/data/command-equivalents.json` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` 2026-12-10 rows' `show isis route` examples (D-7) |
| 5 | Plugin added/changed? | Yes | `internal/plugins/isis/README.md` if it names the route command |
| 6 | Has a user guide page? | Yes | `docs/guide/isis.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | Child 2 |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | No comparison page names the command (census) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/isis/isis-9-spf-rib.md`, `docs/architecture/isis/isis-13-cli-diag-interop.md` |
| 13 | Route metadata keys added/changed? | Yes | IS-IS row keys under `attributes`, in `docs/architecture/isis/isis-13-cli-diag-interop.md` |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/functional-tests.md`, `docs/architecture/testing/interop.md`, `website/use-cases/igp-edge/index.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/release/features/spec-show-rib-8-isis.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every `show isis route` example converted by script (I-3) |

## Design presentation

### What changes
- `show rib isis` (and `show rib | limit protocol isis`) is IS-IS's route table: the D-3 envelope, one row per equal-cost next hop, canonical families, IS-IS fields under `attributes`.
- `show isis route` and the `isis-route-family` kind are deleted (Ruling 2, D-5).
- An explicit compiled IS-IS bus endpoint (`bus { endpoint isis { internal isis; } }`, in-process or `process separate`) with no `fib { }` block now starts the data-plane writer and `rib` before IS-IS, as an `isis { }` block does, and `ze doctor`'s `plugin-dataplane-writer` judges the same producers; a foreign `external { run }` program named like a producer starts no writer (AC-13).

### Before and after
| Operator intent | Before | After |
|-----------------|--------|-------|
| IS-IS routes | `show isis route` | `show rib isis` |
| IS-IS IPv6 routes | `show isis route \| limit family ipv6` (or `show isis route ipv6`) | `show rib isis \| limit family ipv6/unicast` |
| IS-IS route counts | `show isis route \| status` | `show rib isis \| status` |
| Run IS-IS as an explicit bus endpoint with no `fib { }` block | IS-IS starts without `fib-kernel` or `rib`: its routes reach no kernel table and `show rib isis` is refused | `fib-kernel` and `rib` start first, the writer's auto-load reason names IS-IS, and `show rib isis` answers (AC-13) |

### Alternatives set aside
| Alternative | Why set aside |
|-------------|---------------|
| Keep `show isis route` beside `show rib isis` | Two spellings of one answer (`ai/rules/no-layering.md`, I-5) |
| Keep the `isis-route-family` kind on `show rib isis` (shorthand and hyphen forms) | D-4 and commands.md 2026-12-13: canonical registered families only, judged by the shared key's kind |
| Keep the nested `next-hops` list in one row per route | D-3: flat rows, so `\| where next-hop == ...` and `\| sort` work on IS-IS as on every protocol |
| Refuse `show isis route` with a fix naming `show rib isis` | Ruling 2: ordinary refusal only (D-5) |

### Documents departed from
Thomas approved both departures with this design on 2026-12-13. Under D-7 an approved departure corrects the page in the same work, so commit 533a40acb3 rewrote both rows to the "after" text below; the page now states what this child does, and the design table cites both rows as `agrees`.

| Page, row | Departure |
|-----------|-----------|
| `docs/architecture/api/commands.md`, 2026-12-10 (per-command `\| limit` key types) | Rule holds; two sentences name `show isis route` and are reworded in this child's work. Decision, before: "`family` on `show bgp` is a BGP address family and on `show isis route` an IS-IS route family"; after: "`family` on `show bgp` is a BGP address family and on `show rib` the canonical registered family, narrowed to the selected provider's supported families". It forbids, before: "a key judged by the type another command gives the same key name (the BGP address family for `show isis route \| limit family`)"; after: "a key judged by the type another command gives the same key name (the BGP address family for `show neighbor \| limit family`)" |
| `docs/architecture/api/commands.md`, 2026-12-10 (`\| limit family` on `show bgp` and `show bgp rib`) | Rule holds; two sentences name `show isis route` and are reworded in this child's work (the `show bgp rib` wording is child 4's). Decision, before: "The `family` keys of `show isis route` and `show neighbor` have their own command's type and are judged by it, never by the BGP address family"; after: "The `family` key of `show neighbor` has its own command's type and is judged by it, never by the BGP address family, and the `family` key of `show rib` takes the canonical registered family narrowed to the selected provider's supported families". It forbids, before: "judging the `family` key of `show isis route` or `show neighbor` by the BGP address family"; after: "judging the `family` key of `show neighbor` by the BGP address family" |

### Choices for Thomas
None open.

## Implementation Steps

1. **Phase: delete** -- delete the `show isis route` builtin RPC, YANG node, command and pipe declarations, help lines, `showRoute`'s old row type and the `isis-route-family` kind first (no-layering).
   - Tests: `TestShowISISRouteIsUnknownWord`
2. **Phase: provider** -- register the `isis` provider, write its hidden RPC over `routeSnapshot()` and `routeSnapshotV6()` answering the D-3 envelope, apply the forwarded shared keys and views.
   - Tests: `TestISISProtocolProviderDeclared`, `TestISISProviderUnifiedEnvelope`, `TestISISProviderSharedLimitKeys`, `TestISISProviderStatusSummary`, `show-rib-isis-provider`, `show-rib-isis-provider-forked`
3. **Phase: convert** -- convert by script every sender, checker, diagnostic, fixture, testdata, census row, test, comment, doc and help line of the census, and edit the pages of the Documentation Update Checklist.
   - Tests: the AC-12 converted tests, the routing-fixture functional tests, the IS-IS interop scenarios
   - Verify: the AC-9 `git grep`, `./le test isis`, `./le test unit pkg path ./internal/plugins/isis/`
   - Progress (2026-12-16): the code and test senders were converted earlier in this phase. The prose users now name `show rib isis` with canonical families: `docs/architecture/testing/interop.md` (the `isis-import-policy-frr` checker paragraph), `docs/functional-tests.md` (the `isis-ipv6.ci` and `isis-show.ci` rows), `docs/guide/cli.md` (the `| limit` examples), `docs/guide/isis.md` (the IPv6 paragraph, the observing block, and the address-field sentence, which now says that `show rib isis` carries `show rib`'s `prefix` and `next-hop` address fields), `docs/guide/command-reference.md` (the `show isis` section gains the `show rib isis` lines it lost when the route lines were deleted), `features/is-is.md`, `docs/research/isis-implementation-guide.md`, `website/use-cases/igp-edge/index.md`, and `website/data/command-equivalents.json` (`isis-overview` names `show rib`: its validator, `equivalentMapping.validate`, accepts only live catalog paths, and `show rib isis` is not a catalog path). Closed (2026-12-17): `docs/guide/command-catalogue.md` regenerated by be78c5cf5d; `internal/le/interoplab/bgp/check_isis_narrow.go` reads `show rib isis` (f2f84ef306, its RFC3787-5-1 discrimination record re-taken); `test/ui/show-view-word-and-family.ci` seq 7 and 8 and the header comments of `test/isis/isis-ipv6.ci`, `isis-route-install.ci` and `isis-show.ci` converted by 9791c10351. Kept by design: `internal/le/site/testdata/published-command-paths.txt` keeps `show isis route` and `show isis route ipv6`, because it is the pinned snapshot of the 395 command paths gh-pages HEAD 2fa8fa2ad published, read by `TestTheCommandSurfacesClaimOnlyPublishedRoutes` (`internal/le/site/equivalents_test.go`): a history record, never a sender; the revision descriptions on lines 19 and 22 of `internal/plugins/isis/yang/ze-isis-cmd.yang` are history; FRR's own `show isis route` in `check_drain.go`, `check_isis_narrow.go` (`frr(...)`) and the `isis-redist-frr` README is an FRR command; the AC-8 literals in `cmd_show_test.go` and `isis_stage4_test.go` are permitted survivors.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-13 demonstrated |
| Correctness | No fact of today's IS-IS answer is lost (A-1, AC-5); no zero-filled core field |
| Naming | Provider keyed `isis`, the `redistevents` name |
| Data flow | Dispatch only through child 2's forwarding |
| Rule: no-layering | No alias, forwarder or hint from `show isis route` (I-5, I-6) |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `isis` provider answering `show rib isis` | `show-rib-isis-provider` |
| `show isis route` and `isis-route-family` gone | `TestShowISISRouteIsUnknownWord`, AC-9 `git grep` |
| Boot and `ze doctor` count explicit compiled producer endpoints (AC-13) | `TestExplicitProducerEndpointStartsTheDataPlaneWriter`, `TestForeignExternalEndpointNamedLikeAProducerStartsNoWriter`, `TestDataPlaneWriterCheckFromTree`, `TestDoctorWriterRowUsesTheJudgement` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | `show rib isis` authorizes on the canonical line (child 2, D-8); the hidden RPC refuses a typed call (AC-10) |
| Input validation | Every forwarded `\| limit` value was judged by its kind before dispatch; the provider refuses a value that reached it unjudged as a Ze defect, as `unjudgedRouteFamily` does today |

### Failure Routing
| Failure | Route To |
|---------|----------|
| A child-1/2/3 mechanism the provider needs is missing | Stop; that child owns it |
| A field of today's row has no home in D-3 | Put it under `attributes`; never drop it |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- IS-IS needs no extra `| limit` key: its only key today, `family`, becomes the shared canonical key narrowed by the declared supported families, which also retires the last IS-IS acceptance of shorthand family spellings.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| No extra keys or views; supported families `ipv4/unicast`, `ipv6/unicast` | IS-IS-private `family` key and kind | D-4 |
| One row per equal-cost next hop | One row per route with nested `next-hops` | D-3 flat rows |
| Delete `show isis route` with the ordinary refusal | Retired-spelling refusal | Ruling 2, D-5 |

## Known Limitations
- None. The IS-IS-specific fields (`level`, `up-down`, `external`, `external-metric`, `internal-metric`, `unsupported`) are answered under `show rib isis`.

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
- [ ] Required Reading carries `-> Decision:` / `-> Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-13 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/plugins/isis/`, `./le test unit pkg path ./internal/le/interoplab/bgp/`, `./le test unit pkg path ./internal/le/test/netlab/`, `./le test unit pkg path ./internal/le/site/`, `./le test unit pkg path ./internal/component/command/registrywalk/`, `./le test unit pkg path ./internal/component/plugin/server/`, `./le test unit pkg path ./internal/component/plugin/doctor/`, `./le test isis`, the functional tests that drive the routing fixture, and the IS-IS interop scenarios whose checkers changed
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (none in this child)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features: N-A, no wire-visible change

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure

---

## Implementation Summary

### What Was Implemented
- c3e4c95541: deleted `show isis route` (builtin RPC `ze-isis:show-route`, YANG node, command and pipe declarations), `showRoute`, `isisRouteRow`, `parseISISRouteFamilyFilter` and the `isis-route-family` kind (`route_family_kind.go`); `route` after `show isis` gets the ordinary unknown-word refusal.
- 8f9b273729: the `isis` provider of `show rib` (`internal/plugins/isis/show_rib_provider.go` `ribProvider`, `showRIBProvider`, `ribProviderAnswer`, `appendRIBRows`, `ribPrefixCounters`), registered in `register.go` `registerISIS` through `command.RegisterProtocolProvider`; hidden command `show isis rib` (`ze-isis:show-rib`, YANG `ze:hidden`, builtin proxy `forwardShowRIBProvider`); rows built as `ribrows.Row`, keys, views and envelope from `internal/core/rib/ribrows` (`AnswerCounting`, `PrefixCounter`); Tab fixture `register_isis_show_rib_family_completion.go`.
- 533a40acb3: the `docs/architecture/api/commands.md` 2026-12-10 rows reworded (the departure Thomas approved on 2026-12-13, D-7).
- a137cf8f9a (AC-13): boot counts the configured compiled endpoints as producers (`startup_autoload.go` `Server.appendDataPlaneWriterWithReason`, `Server.configuredCompiledPlugins`); doctor `dataPlaneWriterRows` and `autoloadSet` judge the same set.
- ee63a79629: promoted `test/isis/show-rib-isis-provider.ci` and `show-rib-isis-provider-forked.ci`.
- 9791c10351: every sender and reader converted (interoplab checkers through `check_isis_rib.go` `isisRIBPrefixes`, the netlab diagnostic, the routing fixture's `isisRIBRows`, the census row removed, the `.ci` files, docs, website pages).
- be78c5cf5d: command catalogue regenerated.
- f2f84ef306: `check_isis_narrow.go` reads `show rib isis`; RFC3787-5-1 discrimination record re-taken (judge-approved hand-written mutant in `spf/graph.go`).
- Closure: `TestISISProviderAnswerTakesGenericPipes` (`internal/plugins/isis/show_rib_provider_test.go`) and seq 14-18 of `test/isis/show-rib-isis-provider.ci` (drafted under `test/draft/isis/`): AC-5 and AC-6 through the generic pipes, at the unit and at the daemon entry point.

### Bugs Found/Fixed
- AC-13: boot started no data-plane writer and no `rib` for an explicit compiled producer endpoint (a137cf8f9a), covered by `TestExplicitProducerEndpointStartsTheDataPlaneWriter` and `show-rib-isis-provider-forked.ci` (red before the fix).
- Two architecture pages said every stage of a provider line travels to the provider (`docs/architecture/isis/isis-13-cli-diag-interop.md`, `docs/architecture/cli/output-and-pipes.md`); `Dispatcher.forwardToProvider` (`internal/component/plugin/server/provider_forward.go`) forwards only the stages the command and the provider declare, less the selecting one, and the generic pipes run over the answer. Both pages corrected in the closure, with source anchors on `Dispatcher.forwardToProvider`, `withoutProviderSelection`, `partitionPipeChain` and `showRIBPipeDecls`.

### Documentation Updates
- `docs/architecture/isis/isis-13-cli-diag-interop.md`, "Decision: IS-IS routes are the isis provider of `show rib`" (8f9b273729; closure: the forwarded-stage sentence and two added anchors).
- `docs/architecture/cli/output-and-pipes.md`, "One command for many protocols: protocol providers" (8f9b273729; closure: the forwarded-stage sentence and its anchors).
- `docs/architecture/isis/isis-9-spf-rib.md` (c3e4c95541); `docs/architecture/rib/unified-locrib.md` (8f9b273729); `docs/architecture/plugin/plugin-system.md` and `docs/architecture/doctor-and-health-checks.md` (a137cf8f9a); `docs/architecture/api/commands.md` (533a40acb3); `docs/architecture/testing/interop.md`, `docs/functional-tests.md`, `docs/guide/cli.md`, `docs/guide/command-reference.md`, `docs/guide/isis.md`, `docs/research/isis-implementation-guide.md`, `features/is-is.md`, `website/data/command-equivalents.json`, `website/use-cases/igp-edge/index.md` (9791c10351); `docs/guide/command-catalogue.md` (be78c5cf5d).
- `./le doc check all` (2026-12-17, run twice, the second after the closure's page edits): red only on the published-site parity checks against `../gh-pages` and `../wiki` ("run ./le site build"), which list commands several specs removed (`show isis route`, `show isis route ipv6`, `show isis database detail`, `show rib candidates`, `show interface errors`, `clear bgp healthcheck`); the tree's own pages pass. Publishing gh-pages is the site-publication step, outside this spec.

### Deviations from Plan
- AC-5 said `| status` and `| summary` "reach the provider as forwarded stages of the merged set (child 1 C-3)", and the Data Flow and the `TestISISProviderStatusSummary` row repeated it. They are the generic views that run over the provider's answer wherever the line's residual chain runs (in `Dispatcher.Dispatch` for a caller that renders nothing, or in the surface that renders the chain itself: the CLI, an SSH exec channel, the web surface, the editor; the forwarding happens in the daemon on every path): `show rib` declares neither (`showRIBPipeDecls` declares `limit`, `best`, `hidden`, `ecmp`, `totals`, `histogram`; child 3 C-2(a)), so the partition (`partitionPipeChain`) leaves them residual and `Dispatcher.forwardToProvider` never hands them to the provider, which would refuse an undeclared operation (`ribrows.Query.Add`'s default arm). `applyStatus` and `applySummary` (`pipe_tree_ops.go`) read the envelope's top-level counters, so the four IS-IS counters ride there. Every count AC-5 names is answered; the AC-5 text, the Data Flow, the design-table explanations and the TDD row now say so.
- AC-12's published-paths clause is not carried out: `internal/le/site/testdata/published-command-paths.txt` is the pinned snapshot of gh-pages HEAD 2fa8fa2ad, read by `TestTheCommandSurfacesClaimOnlyPublishedRoutes`, a history record and not a sender. It is recorded as an AC-12 survivor, the census row and the `internal/le/site` subsystem line say so, and the spec changes nothing there.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | The census and AC-12 read `internal/le/site/testdata/published-command-paths.txt` as a live sender list to convert | It is a snapshot pinned to gh-pages HEAD 2fa8fa2ad that the `internal/le/site` tests read as that commit's paths | Closure read of `TestTheCommandSurfacesClaimOnlyPublishedRoutes` | Census row, AC-12 survivors and subsystem line corrected |
| approach | AC-5 and AC-6 were mapped to unit tests that ran no generic pipe and no daemon line | The generic pipes run over the answer where the line's residual chain runs (on `ze cli` and an SSH exec channel, the client or the channel renders it), while the forwarding happens in the daemon on every path; only a line through the daemon proves they are not forwarded to the provider and refused | Closure Review Gate Run 1 | `TestISISProviderAnswerTakesGenericPipes`, `.ci` seq 14-18 |
| assumption | The spec and two architecture pages said every stage of a provider line travels to the provider | `Dispatcher.forwardToProvider` forwards only the declared stages of the merged set, less the selecting one | Closure Review Gate Run 2 | Both pages and the spec record corrected |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Register the `isis` provider on `show rib` | Done | `internal/plugins/isis/register.go` `registerISIS`; `show_rib_provider.go` `ribProvider` | |
| D-3 envelope, flat rows, canonical families, IS-IS fields under `attributes` | Done | `show_rib_provider.go` `appendRIBRows`, `ribProviderAnswer` | |
| Delete `show isis route` and `isis-route-family` | Done | c3e4c95541 | |
| Convert every repository user | Done | 9791c10351, be78c5cf5d, f2f84ef306 | published-command-paths snapshot kept (Deviations) |
| AC-13 boot data-plane writer fix | Done | `internal/component/plugin/server/startup_autoload.go` `Server.appendDataPlaneWriterWithReason`, `Server.configuredCompiledPlugins`; `internal/component/plugin/doctor/check_dataplane_writer.go` `dataPlaneWriterRows` | |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestISISProviderUnifiedEnvelope`; `show-rib-isis-provider.ci` seq 3 and 4; interop `isis-import-policy-frr` (and forked, reload, reload-forked) and `isis-max-metric-frr`, whose checkers parse the rows through `check_isis_rib.go` `isisRIBPrefixes` | |
| AC-2 | Done | `TestISISProviderSharedLimitKeys`; `.ci` seq 5 and 6 | |
| AC-3 | Done | `.ci` seq 7 to 10; `TestISISProtocolProviderDeclared` | |
| AC-4 | Done | `TestISISProviderSharedLimitKeys`, `TestISISProviderOtherTableAnswersEmptyEnvelope`; `.ci` seq 11 and 12 | |
| AC-5 | Done | `TestISISProviderStatusSummary`, `TestISISProviderAnswerTakesGenericPipes`; `.ci` seq 14 and 15 | generic views, Deviations |
| AC-6 | Done | `TestISISProviderAnswerTakesGenericPipes`; `.ci` seq 16 to 18 | |
| AC-7 | Done | `show-rib-isis-provider-forked.ci` | red before a137cf8f9a |
| AC-8 | Done | `TestShowISISRouteIsUnknownWord` (`internal/plugins/isis/cmd_show_test.go`) | |
| AC-9 | Done | `git grep` for `show isis route` and `isis-route-family` (Pre-Commit Verification) | survivors as AC-9 lists them |
| AC-10 | Done | `.ci` seq 13 | |
| AC-11 | Done | the provider and the `isis` protocol name register only from the IS-IS package's `init()` (`register.go` `registerISIS`); `cmd/ze/hub/build_tag_isis_absent_test.go` `TestBuildTag_ISIS_Absent` proves the package absent without `ze_isis`; the `route-protocol` kind refuses an unregistered name (child 3) | no dedicated non-IS-IS daemon run |
| AC-12 | Done | `TestISISRIBPrefixesReadsTheRows`, `TestISISRIBPrefixesRefusesWhatIsNotTheTable`, `TestISISImportPolicyCheckerRefusesShorthandFamily` (`check_isis_rib_test.go`); census row removed (9791c10351); interop green 2026-12-17 | published-paths snapshot kept, Deviations |
| AC-13 | Done | `TestExplicitProducerEndpointStartsTheDataPlaneWriter`, `TestForeignExternalEndpointNamedLikeAProducerStartsNoWriter`, `TestDataPlaneWriterCheckFromTree`, `TestDoctorWriterRowUsesTheJudgement` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestISISProtocolProviderDeclared`, `TestISISProviderUnifiedEnvelope`, `TestISISProviderSharedLimitKeys`, `TestISISProviderStatusSummary`, `TestISISProviderAnswerTakesGenericPipes` | Done | `internal/plugins/isis/show_rib_provider_test.go` | |
| `TestShowISISRouteIsUnknownWord` | Done | `internal/plugins/isis/cmd_show_test.go` | |
| AC-12 converted tests | Done | `internal/le/interoplab/bgp/check_isis_rib_test.go`, `check_import_policy_placement_test.go`; `internal/le/test/netlab/live_state_diagnostics_test.go`; `internal/component/command/registrywalk/census_kinds_test.go` | the published-paths test is unchanged (Deviations) |
| AC-13 tests | Done | `internal/component/plugin/server/startup_autoload_explicit_producer_test.go`; `internal/component/plugin/doctor` | |
| `show-rib-isis-provider`, `show-rib-isis-provider-forked` | Done | `test/isis/` | seq 14-18 drafted in closure, promoted by the main thread |
| `isis-show`, `isis-ipv6`, `isis-route-install`, `show-view-word-and-family` | Done | `test/isis/`, `test/ui/` | converted by 9791c10351 |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| (none named) | N-A | The spec names subsystems, not files (`ai/META-DECISIONS.md`, "How agents work"); the change set is the commits listed above |

### Audit Summary
- **Total items:** 5 requirements, 13 ACs
- **Done:** all
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (Deviations: AC-5 mechanism wording, AC-12 published-paths snapshot)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| `show rib isis` answers IS-IS's computed routes in the unified envelope | interop + functional | Docker interop green on 2026-12-17 on the current tree: `isis-max-metric-frr`, `isis-import-policy-frr`, `isis-import-policy-frr-forked`, `isis-import-policy-reload-frr`, `isis-import-policy-reload-frr-forked`; each checker parses `show rib isis` rows and refuses a non-isis or non-canonical row (`check_isis_rib.go` `isisRIBRowVerdict`). RFC3787-5-1 record re-taken over `isis-narrow-metric-frr` reading `show rib isis` (f2f84ef306). `test/isis/show-rib-isis-provider.ci` over the daemon |
| It works with IS-IS forked | functional | `test/isis/show-rib-isis-provider-forked.ci` (red before a137cf8f9a, green after; 80 stress iterations per ee63a79629) |
| `show isis route` deleted with the ordinary refusal | unit | `TestShowISISRouteIsUnknownWord`; IS-IS unit package green and lint clean on 2026-12-17 |
| Every repository user converted | grep + interop | AC-9 `git grep` (Pre-Commit Verification); the five IS-IS interop scenarios above, which run the converted checkers |
| An explicit IS-IS endpoint starts the writer and `rib` (AC-13) | unit + functional | `TestExplicitProducerEndpointStartsTheDataPlaneWriter`; `show-rib-isis-provider-forked.ci` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | Every acceptance criterion is done; the published-paths snapshot is kept by design (Deviations), not left undone | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | owed: recorded by the main thread with `./le spec review record` once the owed runs are green |
| `./le spec review check` | not run |
| Rounds | 5: Run 1 by closing agent a1c363954ad5add9f over the whole diff; Run 2 by an independent reviewer over `TestISISProviderAnswerTakesGenericPipes` and the draft `.ci`; Run 3 by a fresh reviewer over the Run 2 fixes (two ISSUEs, three NOTEs); Run 4 by a fresh reviewer over the Run 3 fixes (one BLOCKER, three ISSUEs, three NOTEs); Run 5 owed, a fresh reviewer over the Run 4 fixes (`docs/architecture/api/commands.md` decision row restored to HEAD, the provider paragraph of `output-and-pipes.md`, the residual-chain wording of `output-and-pipes.md` and `isis-13-cli-diag-interop.md`, the news fragment, this spec's AC-5, Data Flow, Deviation and Mistake Log wording) |
| Reviewer lenses used | Run 1: wiring, functional coverage, removed behaviour, logic, security, docs and design lens, style. Run 2: test sufficiency, docs against the producer |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | Run 1: AC-5 and AC-6 had no test through the entry point, and AC-6 none at all: `TestISISProviderUnifiedEnvelope` runs no pipe. A generic pipe forwarded to the provider would be refused by `ribrows.Query.Add`'s default arm, and nothing proved it is not | `internal/plugins/isis/show_rib_provider_test.go`; `test/isis/show-rib-isis-provider.ci` | `TestISISProviderAnswerTakesGenericPipes`; `.ci` seq 14-18 |
| 2 | ISSUE | Run 2: `isis-13-cli-diag-interop.md` and `output-and-pipes.md` said every stage of the line travels to the provider; `Dispatcher.forwardToProvider` forwards only the declared stages less the selecting one, and the generic pipes run over the answer | `docs/architecture/isis/isis-13-cli-diag-interop.md`, `docs/architecture/cli/output-and-pipes.md` | Both pages reworded, anchored on `Dispatcher.forwardToProvider`, `withoutProviderSelection`, `partitionPipeChain`, `showRIBPipeDecls` |
| 3 | ISSUE | Run 3: `docs/architecture/api/commands.md` still said every stage of the line travels to the provider (the 2026-11-30 decision row's main-session wording) and that `show rib <p>` hands the whole line to the provider (the `show rib` reference block) | `docs/architecture/api/commands.md` | The `show rib` reference block now says the stages of the merged set, less the selecting one, travel to the provider and the generic pipes run over its answer; it and the System RIB inventory row say "hands the query". The decision row is Thomas's and is not edited here (finding 5); the main thread puts its inaccuracy to him |
| 4 | ISSUE | Run 3: "the daemon runs them" is false for the editor and web surfaces, which render the residual chain themselves (`Dispatcher.Dispatch` applies it only when `!CommandContext.RendersResidualChain`) | `docs/architecture/cli/output-and-pipes.md`, `docs/architecture/isis/isis-13-cli-diag-interop.md`, this spec | Reworded to "wherever the line's residual chain runs", anchored on `Dispatcher.Dispatch` and `CommandContext.RendersResidualChain` |
| 5 | BLOCKER | Run 4: the Run 3 fix rewrote the Decision cell of Thomas's 2026-11-30 decision row in `commands.md`; a decision row changes only with his words (`ai/rules/documentation.md`) | `docs/architecture/api/commands.md` | The Decision cell restored to its HEAD text byte for byte; the main thread puts the row's "every stage of the line travels to the provider" to Thomas |
| 6 | ISSUE | Run 4: the general provider paragraph of `output-and-pipes.md` named `\| summary`, `\| status`, `\| where`, `\| sort`, `\| count` as never reaching the provider, but a provider may declare an overridable generic as its own view and then it is forwarded (`pipe_filter.go` `providerViewsRefusal`, `declaredFilterRefusal`; `pipe_catalog.go` marks those five overridable) | `docs/architecture/cli/output-and-pipes.md` | The paragraph defines the operations that never reach the provider as those neither the command nor the provider declares; the five names stay only on the IS-IS page, where IS-IS declares no view |
| 7 | ISSUE | Run 4: the residual-chain parenthetical omitted the CLI and the SSH exec channel, which render the chain themselves (`cli/model_mode.go` `Model.executeOperationalCommand`; `cmd/ze/hub/service_ssh.go` dispatches with `RendersResidualChain: true`) | `docs/architecture/cli/output-and-pipes.md`, `docs/architecture/isis/isis-13-cli-diag-interop.md`, this spec (Data Flow, Deviation, Mistake Log) | "in the dispatcher for a caller that renders nothing, or in the surface that renders the chain itself (the CLI, an SSH exec channel, the web surface, the editor)"; the spec adds that the forwarding happens in the daemon on every path |
| 8 | ISSUE | Run 4: the news fragment said `show rib isis` "gives the same answer as bare `show rib`", but bare `show rib` answers every protocol and IS-IS rows carry a null distance | `website/changes/fragments/show-rib-8-isis.md` | "answers in the same form as bare `show rib`, narrowed to IS-IS" |

Run 1 NOTEs: spec AC-5 wording and AC-12 published-paths clause (Deviations); `appendRIBRows`'s no-next-hop branch is defensive for a state SPF does not publish (keeps a route from being dropped silently); `./le repo check` reports 3 numberparse issues in other sessions' files (`firewall/applied_destinations.go`, `addressgroup/config.go`, `addressgroup/rir_parse.go`); `./le doc check all` gh-pages parity (site publication).
Run 2 NOTEs, fixed in one edit: the spec record of AC-5, the Data Flow and the `TestISISProviderStatusSummary` row (Deviations); the `.ci` AC-6 comment claimed more than seq 16-17 check over the empty envelope and now points at `TestISISProviderAnswerTakesGenericPipes` for row content; the `.ci` header QUESTION now covers the generic pipes running over the answer.
Run 3 NOTEs: `isis-13-cli-diag-interop.md` lost the antecedent of "Its node" (now "The hidden command's node"); the news fragment used repository vocabulary ("envelope", reworded, then corrected again by finding 8); the unit test does not run the daemon path, which the `.ci` covers (no change).
Run 4 NOTEs: AC-5 gave a wrong reason for the provider declaring no `\| status` or `\| summary` view (dropped: the provider simply declares neither); the Deviation, the Mistake Log row and finding 4 shared the omission of finding 7 (fixed with it).

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/isis/show_rib_provider.go` | yes | `ls -l`: 7248 bytes, 2026-12-17 |
| `internal/plugins/isis/show_rib_provider_test.go` | yes | `ls -l`: 20316 bytes |
| `internal/le/interoplab/bgp/check_isis_rib.go`, `check_isis_rib_test.go` | yes | `ls -l`: 5362, 5806 bytes |
| `internal/component/plugin/server/startup_autoload_explicit_producer_test.go` | yes | `ls -l`: 6451 bytes |
| `internal/test/fixture/register_isis_show_rib_family_completion.go` | yes | `ls -l`: 2357 bytes |
| `internal/core/rib/ribrows/answer.go` | yes | `ls -l`: 8746 bytes |
| `test/isis/show-rib-isis-provider.ci`, `show-rib-isis-provider-forked.ci` | yes | `ls -l`: 6430, 3008 bytes; the closure draft `test/draft/isis/show-rib-isis-provider.ci` (8452 bytes) replaces the first on promotion |
| `internal/plugins/isis/route_family_kind.go` | no (deleted) | `ls`: no such file |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 to AC-6, AC-8 | provider rows, keys, generic pipes, refusal | IS-IS unit package green and lint clean on 2026-12-17 (main thread); `TestISISProviderAnswerTakesGenericPipes` owed in the closure run |
| AC-1 to AC-7, AC-10 | daemon path | the promoted `show-rib-isis-provider.ci` and the forked twin, owed in the closure run |
| AC-9 | no sender or recogniser left | `git grep -n 'show isis route'` on 2026-12-17: only `check_drain.go` (`frrShowISISRoute` and its comment) and `check_isis_narrow.go` (`frr(...)`), FRR's command; `published-command-paths.txt` (two snapshot lines); `cmd_show_test.go` and `isis_stage4_test.go` (AC-8 literals); the two revision descriptions of `ze-isis-cmd.yang` (history); the `isis-redist-frr` README (FRR's command). `git grep -n isis-route-family`: no hit outside history records |
| AC-12 | converted readers | interop green 2026-12-17 (Goal Validation); `check_isis_rib_test.go` tests |
| AC-13 | boot and doctor | `startup_autoload_explicit_producer_test.go` and the doctor tests (a137cf8f9a) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show rib isis`, `show rib isis \| limit family ipv6/unicast`, and the generic pipes over it | `test/isis/show-rib-isis-provider.ci` | read: seq 2-18 drive `ze cli` over SSH into the daemon, which forwards to the provider (`routes-l1` appears only in the IS-IS answer) |
| `show rib isis` with IS-IS forked | `test/isis/show-rib-isis-provider-forked.ci` | read: seq 3 asserts process-mode external, seq 4 the same bytes |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestISISProviderUnifiedEnvelope` asserts every former `isisRouteRow` and `RouteSnapshotHop` field at top level or under `attributes` |
| A-2 | confirmed | `showRIBProvider` reads only `routeSnapshot` and `routeSnapshotV6` (`spf_wiring.go`); `spf.Computer` holds only `last` and `lastV6`; `ribProvider` declares `ipv4/unicast` and `ipv6/unicast` |
| A-3 | confirmed | `ribrows.Core` null rules for `ecmp-paths`, `distance` and the empty core fields; `TestISISProviderUnifiedEnvelope` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| isis-13 provider decision | `show_rib_provider.go` `ribProvider`, `appendRIBRows`; `provider_forward.go` `Dispatcher.forwardToProvider` forwards `withoutProviderSelection(declared, protocol)`; `showRIBPipeDecls` declares no `status` or `summary` | yes |
| output-and-pipes provider paragraph | `Dispatcher.forwardToProvider`, `partitionPipeChain` (residual generic operations stay with the answer step) | yes |
| Feature list `features/is-is.md` | 9791c10351 hunk | yes |
| CLI reference and catalogue | `command-reference.md` (9791c10351), `command-catalogue.md` regenerated (be78c5cf5d) | yes |
| RFC status (No) | no RFC behaviour changed; RFC3787-5-1 record re-taken only because its checker changed command | yes |
