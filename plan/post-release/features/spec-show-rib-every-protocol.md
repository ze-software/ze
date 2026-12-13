# Spec: show-rib-every-protocol

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | cli |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | A redesign of the control-plane routing-table command tree: one unified `show rib` across every protocol with a unified row schema and protocol-scoped pipe providers, retiring `show bgp rib` and `show <protocol> route`, not a defect in shipped behavior, so it is post-release work (`ai/META-DECISIONS.md`, "Release scope") |
| RFC gaps | - |
| Depends | `spec-cli-command-rationalization-families` (declares the `show bgp rib`, `show ospf route`, and `show isis route` pipe keys, value kinds, and retired spellings this spec moves), `spec-cli-retired-command-hint` (the general facility that answers a retired whole root command with its replacement, needed to retire `show static`, `show nexthop-table`, and `show ecmp-groups`) |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-13 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Ze spreads control-plane routing tables across ten commands with different path shapes, different envelopes (named object vs bare arrays), different prefix/next-hop/family field names, and inconsistent filtering:

| Command today | Served by | What it answers |
|---------------|-----------|-----------------|
| `show rib` | `sysrib` | Selected Loc-RIB winner per prefix (bare JSON array) |
| `show rib candidates` | `sysrib` | Every Loc-RIB candidate path, nested under `paths[]` per prefix (bare JSON array) |
| `show nexthop-table` | `sysrib` | Resolved Loc-RIB next-hop table |
| `show ecmp-groups` | `sysrib` | Loc-RIB ECMP next-hop groups |
| `show bgp rib` | `bgp-cmd-rib` -> `bgp-rib` / `bgp-adj-rib-in` | BGP's own table: received/advertised/best/adj-rib-in/pre-policy/reason/status/summary, every family (`{"routes":[...]}` except `best` which uses `best-path`) |
| `show bgp rib rpf` | `bgp-cmd-rib` -> `bgp-rib` | Longest-match RPF lookup in the system Loc-RIB (`loc.LPM`) |
| `show ospf route` | `ospf` plugin | OSPFv2 computed routes (bare JSON array, `metric` + `cost`) |
| `show ospf route fast-reroute` | `ospf` plugin | OSPFv2 TI-LFA backup paths |
| `show ospf ipv6 route` | `ospf` plugin | OSPFv3 computed routes |
| `show isis route` | `isis` plugin | IS-IS computed routes (bare JSON array, `ipv4`/`ipv6` family shorthand) |
| `show static` | `static` plugin | Configured static routes including named tables and skipped routes |
| (none) | `connected` plugin | Connected interface prefixes (no command today) |

Meanwhile, two dataplane/OS commands sit cleanly outside the control-plane RIB and stay separate:
- `show route` / `show route lookup` (`iface` component): the OS kernel routing table (with `KernelRoute` JSON keys aligned to `prefix`, `next-hop`, `interface`).
- `show fib {kernel,vpp,dummy,p4}`: the programmed forwarding plane.

On 2026-12-11, an earlier draft proposed `show rib | bgp` (protocol as first pipe view). On 2026-12-12, Thomas established two binding rules in `docs/architecture/api/commands.md`:
1. `| limit` is always pre-processing before any view that replaces the answer, and `| where` is post-processing (`| limit` never follows a view).
2. `show bgp rib <word>` selects by IP form (`longest-match`, `exact`, `prefix`) via `command.SelectByFirstAccepting`.

On 2026-12-13, after comparing the current commands against Junos, Nokia SR OS, Arista EOS, and Cisco IOS XR, Thomas approved the unified design for `show rib`:
- **One control-plane RIB command (`show rib`)** whose default selector uses `command.SelectByFirstAccepting` in deterministic order:
  1. IP address -> `| limit longest-match <ip>`
  2. CIDR prefix -> `| limit exact <cidr>`
  3. IP prefix fragment (`10.0.`, `2001:db8:`, `10.0.0.0/2`) -> `| limit prefix <fragment>`
  4. Registered protocol name (`bgp`, `ospf`, `isis`, `static`, `connected`, `bmp`, ...) -> `| limit protocol <name>`
- **`show rib bgp` is pure shortcut sugar for `show rib | limit protocol bgp`**, so every `| limit` stage precedes every view (`show rib bgp | limit peer edge1 | advertised`, `show rib bgp | limit family ipv4/unicast | status`), obeying the 2026-12-12 pre-vs-post rule without exception.
- **Ergonomic sugar pipe views stay** (`| best`, `| hidden`, `| ecmp`, `| received`, `| advertised`, `| sent-received`, `| fast-reroute`, `| skipped`, `| adj-rib-in`, `| pre-policy`, `| reason`, `| status`, `| summary`, `| count`, `| totals`, `| histogram`, `| graph`), even when `| limit` or `| where` could express the same query, with one canonical word per concept (`| best` for winning/preferred routes).
- **Modular protocol-scoped pipe providers:** each protocol plugin registers its own provider on `show rib` (in-tree or Stage 1 external plugin) declaring its extra `| limit` keys, value kinds, extra sugar views, supported families, and hidden RPC command. No central list hardcodes a protocol.
- **Unified data structure:** every `show rib` row answer returns a named envelope `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}` with flat one-row-per-path rows, shared core top-level fields (`prefix`, `family`, `protocol`, `selected`, `next-hop`, `interface`, `distance`, `metric`, `age`, `table`, `route-type`, `hidden`, `hidden-reason`, `ecmp-paths`), and protocol-specific fields nested under `attributes` with declared nested pipe lookup.
- **Retirements and Loc-RIB children:** retire `show bgp rib`, `show bgp rib rpf`, `show rib candidates`, `show nexthop-table`, `show ecmp-groups`, `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route`, `show isis route`, and `show static`, each answering with its exact `show rib` replacement. Move Loc-RIB utility subjects to `show rib rpf` (owned by `sysrib`, working without `ze_bgp`) and `show rib nexthop`.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/commands.md` - "Design decisions": pipe-wins, per-command `| limit` key types, `SelectByFirstAccepting`, `| limit` pre-processing vs `| where` post-processing, view words, view-versus-child refusal, warning for an object named like a hiding word, nested `attributes` lookup.
  -> Decision: a command path names the subject and stops; scope, presentation, and format are pipe operations (2026-08-21).
  -> Decision: `| limit` is always pre-processing before views, and `| where` is post-processing (2026-12-12).
  -> Decision: one word after a command is judged as child command, then declared view, then default selector (`SelectByFirstAccepting`) (2026-12-09, 2026-12-12).
  -> Constraint: every `| limit` key declares its value kind, and Tab completes enumerable kinds from the same registry the check reads (2026-12-10).
- [ ] `docs/architecture/cli/output-and-pipes.md` - "Why one rich data tree beats fragmented subcommands", "Depth-limited rendering", "Lazy server-side evaluation for heavy collections".
  -> Decision: one rich tree per subject, flat row lists with identity fields, named envelope, lazy materialization of heavy protocol tables.
  -> Constraint: bare `show rib` never dumps protocol-private tables unless `| limit protocol <p>` selects that protocol provider.
- [ ] `docs/architecture/rib/unified-locrib.md` - unified Loc-RIB arbitration and candidate paths.
  -> Constraint: `sysrib` arbitrates across all route-producing protocols without hardcoding protocol names; BGP mirrors only its best path for CIDR families into Loc-RIB.
- [ ] `ai/doors/system.md`, `ai/doors/commands-cli.md`, `ai/doors/forwarding.md`, `ai/doors/bgp-plugins.md`, `ai/doors/bgp-engine.md`, `ai/doors/routing-protocols.md`, `ai/doors/plugin-infra.md`, `ai/doors/system-plugins.md`, `ai/doors/api-surfaces.md`.
  -> Constraint: a command lives with its owner; core packages never hardcode plugin protocol names (`ai/doors/commands-cli.md`).
  -> Constraint: every protocol provider must work across process boundaries (forked `sysrib` or forked protocol plugin) (`ai/doors/system.md`).
  -> Constraint: `ze_bgp`, `ze_ospf`, and `ze_isis` compile their protocol out; always-on code (`sysrib`, `command`) never imports them (`ai/doors/system.md`).

**Key insights:**
- BGP mirrors only its single best path for CIDR families into Loc-RIB (`internal/component/bgp/plugins/rib/rib_bestchange.go`). OSPF, IS-IS, static, and BMP likewise hold paths (non-winning candidates, TI-LFA backups, named-table/skipped statics, BMP monitored tables, non-CIDR BGP families) that Loc-RIB never holds. Dispatching `show rib | limit protocol <p>` to `<p>`'s registered protocol provider lets one command reach both the cross-protocol Loc-RIB (bare `show rib`) and each protocol's complete table (`show rib <p>` / `show rib | limit protocol <p>`) without duplicating tables in `sysrib` or splitting `show rib <p>` from `show rib | limit protocol <p>`.
- `show bgp rib rpf` (`internal/component/bgp/plugins/rib/rib_commands.go`, `rpfLookup`) already executes `loc.LPM` against the system Loc-RIB rather than BGP's table, so moving it to `show rib rpf` in `sysrib` removes an unnecessary dependency on `ze_bgp` and eliminates the last child under `show bgp rib`.
- `show rib` today uses bare JSON arrays (`[]ribRow`, `[]candidateEntry`), `show bgp rib | best` uses `best-path` instead of `routes`, OSPF/IS-IS use bare arrays and shorthand family strings (`ipv4`/`ipv6`), and `show rib candidates` nests `paths[]` per prefix (preventing direct `| where protocol == ospf` or `| sort distance` on rows). Standardizing on a single named `routes` envelope with flat one-row-per-path rows and nested `attributes` makes generic pipes (`| where`, `| sort`, `| select`, `| count`, `| json`) work identically across every protocol.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/sysrib/register.go` - declares `show rib` (bare array of selected routes), `show rib candidates` (default selector `prefix`, retired `prefix <prefix>`), `show nexthop-table`, and `show ecmp-groups`; `routeViewCommandHandler` dispatches among them.
- [ ] `internal/component/sysrib/candidates.go` - `candidateEntry` nests `paths[]` per prefix (`candidatePath`: `source`, `instance`, `next-hop`, `interface`, `distance`, `metric`, `tag`, `level`, `route-type`, `selected`, `hidden`, `hidden-by`, `chain`); `candidatesPipeDecls` declares `| limit prefix` with kind `network-prefix`.
- [ ] `internal/component/sysrib/register_value_kind.go` - registers the `network-prefix` kind in `sysrib` so builds without `ze_bgp` have a prefix value kind.
- [ ] `internal/component/sysrib/sysrib.go` - `showRIB` renders one selected route per prefix as a bare array.
- [ ] `internal/component/bgp/plugins/cmd/rib/rib.go` - declares `show bgp rib` and its child `show bgp rib rpf`, calls `RegisterChildBoundary("show bgp rib")`, registers `| limit` keys (`peer`, `family`, `prefix`, `exact`, `covering`, `longest-match`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `asn`, `protocol`), registers `SelectByFirstAccepting` for IP forms, declares views (`received`, `advertised`, `sent`, `sent-received`, `candidates`, `best`, `reason`, `adj-rib-in`, `pre-policy`, `status`, `summary`, `count`, `totals`, `histogram`), and forwards to `bgp-rib` or `bgp-adj-rib-in`.
- [ ] `internal/component/bgp/plugins/cmd/peer/summary.go` - `fetchRIBSummary` dispatches `show bgp rib | status` (and `| limit family <fam> | status`) to populate `show bgp` route counts.
- [ ] `internal/component/bgp/plugins/cmd/peer/show_bgp_retired.go` - declares retired spellings on `show bgp` (`peer rib`, `adj-rib-in`, `adj-rib-in status`, `adj-rib-in pre-policy`) whose fixes currently point to `show bgp rib`.
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - serves `show bgp rib` and `show bgp rib rpf` (`rpfLookup` queries `loc.LPM(fam, addr)` against Loc-RIB).
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline.go` - parses BGP RIB pipeline operations and builds the `{"routes": [...]}` JSON document for received/advertised/sent-received views.
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline_best.go` - builds the `| best` payload, currently emitting `"best-path"` instead of `"routes"` and using a separate row layout.
- [ ] `internal/component/bgp/plugins/rib/rib_bestchange.go` - `mirrorToLocRIB` mirrors only BGP's best path for CIDR families into Loc-RIB.
- [ ] `internal/component/bgp/plugins/rib/rib_inject.go` - `showProtocolPipeline` serves injected protocol RIBs (BMP) stored in `ribInPool`; `refuseProtocolScope` formats error/fix strings naming `show bgp rib`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib.go` - declares hidden plumbing commands (`request bgp adj-rib-in query-routes`, `query-pre-policy`, `query-status`) whose help text names `show bgp rib`.
- [ ] `internal/component/bgp/plugins/bmp/cmd_show_view.go` - `branchRIB` dispatches `show bgp rib | limit protocol bmp`.
- [ ] `internal/component/plugin/server/startup.go` - `validatePipeDecls` refuses a plugin declaring pipes on a command path it does not own.
- [ ] `internal/component/command/command_scope.go` - `RegisterDefaultSelector`, `SelectByFirstAccepting`, `RegisterRetiredSpellings`, `RegisterChildBoundary`, `RegisterPluginCommandDeclarations`.
- [ ] `internal/component/command/tail_judgment.go` - `CanonicalLine` judges a single trailing word as child command, then view, then default selector (`SelectByFirstAccepting`), then leftover refusal.
- [ ] `internal/component/command/pipe_partition.go` - partitions a pipeline into command-owned vs generic stages and enforces the 2026-12-12 rule that `| limit` must precede answer-replacing views.
- [ ] `internal/component/command/pipe_operations.go` - generic pipe catalog (`limit`, `where`, `select`, `hide`, `sort`, `count`, `status`, `summary`, etc.) and command override lookup.
- [ ] `internal/component/command/pipe_filter_plugin.go` - `RegisterPluginPipeFilters` enforces one operation set per command path.
- [ ] `internal/component/command/view_child.go` - `RegisterCommandPath` and `ViewChildClash` refuse a view named like a child command.
- [ ] `internal/component/command/alias.go` - `RegisterAliases` and `RegisterPluginAliases` manage pipe aliases and child collision checks.
- [ ] `internal/core/redistevents/registry.go` - `RegisterProtocol`, `ProtocolNames`, `ProtocolIDOf`; production protocols today are `bgp`, `bmp`, `ospf`, `isis`, `static`, `connected`, `kernel`, `as112`, `ipsec`, `l2tp`, `pppoe`, and `rsvpte`.
- [ ] `internal/plugins/ospf/cmd_show.go` - declares `show ospf route`, `show ospf route fast-reroute`, and `show ospf ipv6 route` via `ospfViewForwarder`.
- [ ] `internal/plugins/ospf/cmd_pipes.go` - registers OSPF route pipe filters and views.
- [ ] `internal/plugins/ospf/instance_snapshots.go` - builds OSPF route snapshot rows for `show ospf route` and `show ospf ipv6 route`.
- [ ] `internal/plugins/ospf/debug_wiring.go` - wires OSPF route inspection handlers.
- [ ] `internal/plugins/ospf/spf/route.go` - defines the computed OSPF `Route` struct (`Prefix`, `NextHops`, `Cost`, `Type`, `AreaID`, `RouterID`, backups).
- [ ] `internal/plugins/isis/cmd_show.go` - declares `show isis route` with default selector `| limit family`.
- [ ] `internal/plugins/isis/show_views.go` - renders IS-IS route rows as a bare array with `ipv4`/`ipv6` family labels.
- [ ] `internal/plugins/static/register.go` - declares `show static` (`showRoutes`), including named-table and skipped routes.
- [ ] `internal/plugins/static/inject.go` - injects active static routes into Loc-RIB while keeping skipped/named-table entries in static state.
- [ ] `internal/plugins/static/register_shapes.go` - declares `show static` display shapes and column orders.
- [ ] `internal/plugins/connected/connected.go` - `routeObserver` holds active connected interface prefixes and currently registers no command.
- [ ] `internal/component/iface/cmd/show_route.go` - serves `show route` (OS kernel routes), emitting `KernelRoute` JSON with `destination`, `nexthop`, `device` keys instead of `prefix`, `next-hop`, `interface`.
- [ ] `internal/component/iface/cmd/show_route_lookup.go` - serves `show route lookup` (OS kernel route lookup).

**Behavior to preserve:**
- Every query previously answered by `show rib`, `show rib candidates`, `show nexthop-table`, `show ecmp-groups`, `show bgp rib`, `show bgp rib rpf`, `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route`, `show isis route`, and `show static` remains answerable through `show rib` (or `show rib rpf` / `show rib nexthop`) with no loss of protocol information.
- `show bgp` (sessions, peers, capabilities, statistics, history, summary, status), `clear bgp rib in|out|out-excluding-owner`, and `request bgp rib inject|withdraw|fastpath` keep their paths.
- `show route` / `show route lookup` (OS kernel table) and `show fib {kernel,vpp,dummy,p4}` (dataplane FIB) remain distinct subjects outside `show rib`.
- The warning for a configured object named like a hiding word: a BGP peer named `rib` still produces a commit warning with the fix `show bgp | limit peer rib`.
- `| limit` always precedes views (`docs/architecture/api/commands.md`, 2026-12-12); `| where` always filters post-answer.

**Behavior to change:**
- Bare `show rib` answers all Loc-RIB candidate paths across protocols, flat one-row-per-path in the unified `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}` envelope, with `selected`, `hidden`, and `hidden-reason` marked.
- `show rib | best` (or `show rib best`) narrows bare `show rib` to selected winning paths (today's bare `show rib` semantics) in the same `routes` envelope.
- `show rib | hidden` narrows to hidden candidate paths; `show rib | ecmp` narrows to ECMP multipath routes (retiring `show ecmp-groups`).
- `show rib`'s default selector uses `SelectByFirstAccepting` in order: (1) IP address -> `| limit longest-match <ip>`, (2) CIDR prefix -> `| limit exact <cidr>`, (3) IP prefix fragment -> `| limit prefix <frag>`, (4) registered protocol name -> `| limit protocol <proto>`.
- `show rib <proto>` and `show rib | limit protocol <proto>` dispatch to `<proto>`'s registered protocol provider (or to `sysrib` filtering Loc-RIB when `<proto>` is registered in `redistevents` with no separate provider), merging `<proto>`'s extra `| limit` keys and sugar views into validation and completion.
- `show rib bgp` defaults to BGP's `received` routes, accepts all existing BGP `| limit` keys (`peer`, `family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `next-hop`, `table`, `origin`, `rpki`, `stale`) and sugar views (`| received`, `| advertised`, `| sent-received`, `| best`, `| candidates`, `| reason`, `| adj-rib-in`, `| pre-policy`, `| status`, `| summary`, `| count`, `| totals`, `| histogram`), and returns the unified `routes` envelope (including `| best`, replacing `best-path`) with BGP path attributes nested under `attributes`.
- `show rib ospf` combines OSPFv2 and OSPFv3 under canonical `family` (`ipv4/unicast`, `ipv6/unicast`), with `| fast-reroute` replacing `show ospf route fast-reroute`; `show rib isis` uses canonical `family` (`ipv4/unicast`, `ipv6/unicast`); `show rib static` exposes static routes including named tables and `| skipped`; `show rib connected` exposes connected interface prefixes; `show rib bmp` exposes BMP monitored routes.
- `show rib rpf` moves from `bgp-rib` to `sysrib`; `show rib nexthop` replaces `show nexthop-table`.
- `show bgp rib`, `show bgp rib rpf`, `show rib candidates`, `show nexthop-table`, `show ecmp-groups`, `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route`, `show isis route`, and `show static` are retired, each answering with a problem, a why, and its exact `show rib` replacement.
- `show route` (`KernelRoute`) aligns its JSON field names to `prefix`, `next-hop`, and `interface` (matching `show rib`'s core vocabulary).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| System RIB candidates and selected reads | `internal/component/sysrib/candidates.go` `candidateEntryOf`, `internal/component/sysrib/sysrib.go` `showRIB` | `show rib candidates` returns nested `paths[]` per prefix; `show rib` returns bare array of selected routes | Extends and reshapes: bare `show rib` flattens candidates to one-row-per-path in the named `routes` envelope; `\| best` filters to selected winners; `\| hidden` filters to hidden paths; `\| ecmp` filters to ECMP routes; `\| limit` adds `protocol`, `family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table` |
| Loc-RIB RPF lookup and next-hop table | `internal/component/bgp/plugins/rib/rib_commands.go` `rpfLookup`, `internal/component/sysrib/register.go` (`show nexthop-table`, `show ecmp-groups`) | `show bgp rib rpf` queries `loc.LPM` via `bgp-rib`; `show nexthop-table` and `show ecmp-groups` sit at root | Moves and replaces: `rpfLookup` moves to `sysrib` as `show rib rpf` (working without `ze_bgp`); `show nexthop-table` moves to `show rib nexthop`; `show ecmp-groups` retires into `show rib \| ecmp`; `RegisterChildBoundary("show rib")` isolates both child commands |
| Multi-kind default selector | `internal/component/command/command_scope.go` `SelectByFirstAccepting`, `internal/component/command/tail_judgment.go` `CanonicalLine` | `show bgp rib` uses `SelectByFirstAccepting` for `longest-match`, `exact`, and `prefix` | Extends: `show rib` registers `SelectByFirstAccepting` in order `longest-match`, `exact`, `prefix`, `protocol`, so `show rib 10.1.1.1`, `show rib 10.0.0.0/24`, `show rib 10.0.`, and `show rib bgp` all rewrite to `\| limit` in one place |
| Pipeline partition and `\| limit` ordering | `internal/component/command/pipe_partition.go` `partitionPipeChain` | Validates command-owned `\| limit` keys/views and refuses `\| limit` after answer-replacing views | Extends: when `\| limit protocol <p>` is present on a provider-enabled command (`show rib`), merges `<p>`'s registered extra `\| limit` keys and sugar views into validation and refuses mismatched or unqualified protocol-only keys/views with exact fixes |
| Pipe filters and one-set-per-path rule | `internal/component/command/pipe_filter.go`, `internal/component/command/pipe_filter_plugin.go` `RegisterPluginPipeFilters`, `internal/component/plugin/server/startup.go` `validatePipeDecls` | A plugin declares operations only on paths it owns, and a path holds one operation set | Preserved and extended: `show rib`'s base set stays `sysrib`'s alone. A separate `ProtocolProvider` registry holds each protocol's extra keys, extra views, supported families, and hidden RPC, keyed by `(command, protocol)`, with collision checks on both sides of the process boundary |
| Plugin-to-plugin hidden plumbing RPCs | `internal/component/bgp/plugins/adj_rib_in/rib.go` `commandDecls` (`Hidden`), `pluginserver.Dispatcher.ForwardToPlugin` | `bgp-cmd-rib` forwards `\| adj-rib-in` and `\| pre-policy` to hidden commands on `bgp-adj-rib-in` | Extends: `Dispatcher` forwards `show rib \| limit protocol <p>` to `<p>`'s registered hidden RPC (via `DirectBridge` in-process or RPC when forked), and refuses direct operator invocation of any provider's hidden RPC with the exact `show rib <p>` fix |
| Retired spellings and whole-command retirement | `internal/component/command/command_scope.go` `RegisterRetiredSpellings`, `plan/post-release/features/spec-cli-retired-command-hint.md` | Refuses retired child words under living parents (`show bgp`, `show ospf`, `show isis`, `show rib`) and retired root commands (`show static`, `show nexthop-table`, `show ecmp-groups`) with exact fixes | Extends: retires `rib` (and `rib rpf`) on `show bgp`, `candidates` on `show rib`, `route` (and `ipv6 route`) on `show ospf`, `route` on `show isis`, plus `show static`, `show nexthop-table`, `show ecmp-groups` via `spec-cli-retired-command-hint` |
| Hiding-word configuration warning | `docs/architecture/api/commands.md` (2026-12-11 row) | Warns about configured objects named like a child-command word of their selecting command | Extends: widens derivation to include retired-spelling words from the same registry so a BGP peer named `rib` keeps its warning after `show bgp rib` is retired |
| Value kinds and redistribution protocol registry | `internal/component/command/value_kind.go`, `internal/core/redistevents/registry.go` `ProtocolNames`, `ProtocolIDOf`, `internal/component/sysrib/register_value_kind.go` | `route-protocol`, IP address, and prefix-fragment kinds live in BGP (`ze_bgp`); `network-prefix` lives in `sysrib` | Moves to `sysrib` (always linked): `route-protocol`, `ip-address`, `network-prefix`, `ip-prefix-fragment`, and canonical `route-family` kinds are available in every build without `ze_bgp`; duplicate BGP registrations are deleted |
| Unified route payload and nested attribute lookup | `docs/architecture/api/commands.md` (2026-11-24 row), `internal/component/bgp/plugins/rib/rib_pipeline.go` | `show bgp rib` nests BGP path attributes under `attributes` and supports nested pipe lookup; `best`, `sysrib`, `ospf`, `isis`, `static` each differ | Extends uniformly: every `show rib` producer emits `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}` with shared top-level core fields and protocol-specific fields under `attributes` |
| Kernel route display | `internal/component/iface/cmd/show_route.go` `KernelRoute` | Emits `destination`, `nexthop`, `device` on `show route` | Aligns JSON keys to `prefix`, `next-hop`, `interface` while keeping `show route` as the separate OS kernel table command |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "a command path names the subject and stops; scope, presentation and format are pipe operations after it" | agrees | `show rib` is the single control-plane RIB subject; protocol, prefix, family, and peer scoping use `\| limit` and sugar views after it. `show rib rpf` and `show rib nexthop` are distinct child subjects, not scope or presentation subcommands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere, such as to a file, and it never changes what the command does. Every pipe operation has a generic implementation that works on any answer. A command may replace the generic implementation of any operation that works on its data with its own, provided its answer has the same data format as the generic's. The output format, paging, `save` and `log` only shape or deliver the answer, so a command never replaces them" | departs | On a command open to protocol providers (`show rib`), `\| limit protocol <p>` hands the query to `<p>`'s registered protocol provider (another plugin's table holding paths bare `show rib`'s Loc-RIB does not store, such as non-best BGP paths, non-CIDR BGP families, TI-LFA backups, or skipped static routes) and merges `<p>`'s extra `\| limit` keys and sugar views into the pipeline. Every provider still emits the unified `routes` envelope and core fields so generic pipes (`\| where`, `\| sort`, `\| select`, `\| json`, `\| save`) work identically. Thomas approved `show rib bgp` as shortcut for `show rib \| limit protocol bgp` on 2026-12-13. After this work the row records protocol-provider dispatch for `\| limit protocol <p>` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | No storage, restart, or restore path changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Every `show rib` answer uses the named `routes` envelope with scalar summary counters (`routes-total`, `prefixes-total`, `routes-selected`), rendering cleanly under this layout rule |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | `show bgp` keeps its sessions, peers, and views; `rib` becomes a retired spelling on `show bgp` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface mutation command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell interface command changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Each operational subject owns one rich, logically nested data tree" | agrees | Control-plane routing tables consolidate under one subject `show rib`; protocol tables materialize lazily only when `\| limit protocol <p>` (or `show rib <p>`) selects them |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Ad-hoc single-key pipe names outside `\| limit <key> <value>`" | agrees | Every keyed narrowing uses `\| limit <key> <value>` (`\| limit protocol bgp`, `\| limit peer edge1`, `\| limit family ipv4/unicast`). Sugar words (`\| best`, `\| hidden`, `\| ecmp`, `\| received`, `\| advertised`, `\| fast-reroute`, `\| skipped`) are zero-argument named views, not single-key filters |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Structured formats (`\| json`, `\| yaml`, `\| ndjson`, `\| raw`) never change shape with screen width" | agrees | No renderer width behavior changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | Every `show rib` row answer emits a flat `routes` list carrying identity fields (`prefix`, `family`, `protocol`, `next-hop`) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | None of those five `show bgp` peer-row commands changes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Uniform route payload shape and pipe lookup: Nest `show bgp rib` path attributes under `attributes` to match `show bgp rib best` uniformly (separating route metadata from BGP path attributes on both commands), and teach pipe operators (`display`, `where`, `resolve`, `origin`) nested attribute lookup." | departs | The rule holds and extends uniformly across all `show rib` protocols and views (including `\| best`, which also emits `"routes"` instead of `"best-path"`): shared core route metadata sits at top level and protocol-specific fields nest under `attributes` with nested pipe lookup. The row names the retired paths `show bgp rib` and `show bgp rib best`, so it is reworded to `show rib` / `show rib bgp` and `\| best` in the same work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show rib` declares one default selector via `SelectByFirstAccepting` in `sysrib`, rewritten in one place by the dispatcher; two bare words remain refused with the explicit `\| limit` fix |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "When the one word typed after a command names a view that command registers" | agrees | A single word after `show rib` is judged in order: registered child command (`rpf`, `nexthop`), then registered view (`best`, `hidden`, `ecmp`, `status`, `summary`), then `SelectByFirstAccepting` (`longest-match`, `exact`, `prefix`, `protocol`), so `show rib best` runs as `show rib \| best` and `show rib bgp` runs as `show rib \| limit protocol bgp` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A word left over after a command's declared grammar" | agrees | Any word after `show rib` that is not a child, view, IP form, or registered protocol is refused with a problem, a why, and an explicit `\| limit` fix |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "Every command declares, for each of its `\| limit` keys, the type of the key's value, and has its default key: a word typed after the command is the value of that default key, judged by that key's type. The type belongs to the command's key, so the same key name has a different type on another command: `family` on `show bgp` is a BGP address family and on `show isis route` an IS-IS route family, `prefix` on `show bgp rpki` is an IP prefix, and `protocol` on `show bgp rib` is a protocol the RIB has registered. A value the key's type refuses is refused with a problem, a why and a fix, never answered with no rows. Thomas said (voice-transcribed): "You should have a default key for each limit for each command and therefore the type of limit change for each command"; this row is the reading taken of that sentence, and its examples are not his words" | departs | Every `\| limit` key on `show rib` and every protocol-scoped extra key still declares its value kind and refuses bad values. Two details change: (1) `show isis route` and `show bgp rib` are retired into `show rib`, and (2) `\| limit family` on `show rib` uses canonical registered Ze families (`ipv4/unicast`, `ipv6/unicast`, `l2vpn/evpn`, ...) across all protocols, narrowed to each provider's supported families, rather than a separate `ipv4`/`ipv6` type on IS-IS. The row's examples are updated in the same work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type (the `address-family` value kind), the value is a registered BGP address-family name only (`ipv4/unicast`): it is judged by that type's check, the address-family registry lookup with no shorthand expansion, so `show bgp \| limit family ipv4` stays refused, its fix naming `show bgp \| limit family ipv4/unicast`, and `show bgp rib \| limit family ipv4`, which today answers no rows, is refused the same way. The short forms `ipv4`, `ipv6` and `l2vpn` live only as hints in the fix of a retired `show bgp` spelling (`show bgp ipv4`, `show bgp family ipv4`, `show bgp summary ipv4`), as literal words the command's declared retired-spelling list carries. Tab in the value position of such a key offers the registered family names. The `family` keys of `show isis route` and `show neighbor` have their own command's type and are judged by it, never by the BGP address family. Asked whether `show bgp \| limit family ipv4` should newly read as `ipv4/unicast`, Thomas answered (voice-transcribed): "I would say Keep it refused as long as the tab completion offers the autocomplete for the family". Which keys have the BGP address family as their type follows from the per-command key types of the row above; it is not part of his answer" | departs | The rule holds: `\| limit family` on `show bgp` and `show rib` accepts only canonical registered family names (`ipv4/unicast`, `ipv6/unicast`, `l2vpn/evpn`, ...) with Tab completion and refuses `ipv4`/`ipv6`/`l2vpn` with exact fixes. `show bgp rib` and `show isis route` are retired into `show rib` (where `show rib isis \| limit family` uses canonical registered families supported by IS-IS, while `show neighbor` keeps its own key). The row is reworded in the same work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A retired spelling whose word stands for the value of one of the command's `\| limit` keys fills that word into its fix only when the key's declared value check accepts it, and answers any other word with the same refusal and a placeholder fix that does not copy the word: `show bgp rpki roa 192.0.2.0/24` gets the fix `show bgp rpki \| roas \| limit prefix 192.0.2.0/24`, `show bgp rpki roa 64500` the fix `show bgp rpki \| roas \| limit asn 64500`, and `show bgp rpki roa foo` the fix `show bgp rpki \| roas \| limit prefix <pfx>`. The check is the type of the key (the row on per-command `\| limit` key types): `prefix` of `show bgp rpki` is an IP prefix and `asn` an AS number, `peer` of `show bgp irr` is one peer, named or addressed, and `protocol` of `show bgp rib` a protocol the RIB has registered. The same type refuses a bad value typed on the pipe itself (`show bgp rpki \| roas \| limit prefix foo`) with a problem, a why and a fix. Shown the fixes and the pipe refusal above, Thomas answered (voice-transcribed): "silent wrong answer are a no no. but what you explained is what I want to see in term of user experience". The four types follow from the per-command key types; they are not part of his answer" | departs | The rule holds unchanged for every retired spelling, including the newly retired route commands. The row names `protocol` of `show bgp rib`, which moves to `protocol` of `show rib`, so the row is reworded in the same work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | `show rib` registers child commands `rpf` and `nexthop` only; neither shared views (`best`, `hidden`, `ecmp`, `status`, `summary`, `count`, `totals`, `histogram`) nor any protocol provider's name or extra views may collide with a child command of `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key, is reached only through the pipe, and Ze warns about it: the warning names the object and the pipe form that reaches it, so a BGP peer named `rib` is told that `show bgp \| limit peer rib` reaches it, because `show bgp rib` runs the RIB command. It is a warning and never a refusal: the configuration keeps the name. The names warned about are derived from the command registry, as the child-command words of every command whose default key selects that kind of object, so a child command registered later is warned about with no other edit. Interface names keep their refusal, from a set `ValidateIfaceName` derives from the same tree. Thomas chose this, the option the main session offered him on 2026-12-11; this row is the reading taken of his choice, and its wording and examples are not his words" | departs | Once `show bgp rib` is retired, `rib` after `show bgp` is a retired spelling rather than a child command, yet it still hides a peer named `rib` from the one-word form. This design widens the derivation to include both child-command words and retired-spelling words from the command registry (AC-17), keeping it a warning with no side list. After this work the row names both word classes and updates its example |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "The one word typed after `show bgp rib` is an IP form and only an IP form, as on other routers, where the word after the route-table command is an address or a prefix and the peer is named by its own keyword: an address runs as `show bgp rib \| limit longest-match <address>`, the longest match as `show ip bgp <address>` answers on other routers: the received paths of the most specific prefix containing the address, that prefix taken over every selected peer, one per address family, each row marked `best` or not, and no row when no route contains the address; a prefix runs as `show bgp rib \| limit exact <prefix>`, the received paths of that prefix alone; and the start of an IPv4 or IPv6 prefix as Ze prints it (`10.0.`, `10`, `2001:db8:`, `10.0.0.0/2`) as `show bgp rib \| limit prefix <text>`, judged in that order. Any other word (a peer name, an AS number, a glob, a family, a community, a word with no colon that only an IPv6 prefix could begin, such as `fe80`) is refused with a problem, a why and the explicit `\| limit` form of the key it most likely meant: `show bgp rib member-a` is fixed by `show bgp rib \| limit peer member-a`, `show bgp rib 65000` by `show bgp rib \| limit asn 65000`. `show bgp rib` gains `\| limit asn <N>`, the routes learned from the peers whose remote AS is N; it is a key, never the default. `show bgp` keeps `peer` as its default key. Thomas answered (voice-transcribed): "use the IP as default and only the IP and if you want the other field you have to be explicit with \| limit", then "we can be clever for all form of IP 10.0. or /8 but nothing but IP ..", and on the AS: "can show bgp rib 65000 be show bgp rib \| limit asn 65000 ?? not as as shortcut, can the \| limit asn be a feature or not ?", then "ok I want it then". Told that `\| limit covering` lists every prefix containing the address, Thomas answered (voice-transcribed): "longest match", and then "match other vendors behaviour". The fragment grammar, the refusal's keys, the meaning of `asn` (the neighbour's AS, not the origin or the path), and the reading of "longest match" and "match other vendors behaviour" (the new key `\| limit longest-match`, the longest prefix taken over the whole selection rather than per peer, the received scope that carries the best mark, `\| limit covering` kept as the key listing every covering prefix, the prefix form an exact match) are the main session's reading, not his words. The vendor behaviour is in the 2026-12-12 rows of `## Facts` on this page. Cisco IOS XR is verified on its `show bgp` command reference page, which says that an address with no mask or prefix length displays the longest matching prefix. FRR is verified from its source: `show_ip_bgp_route` answers `A.B.C.D` through `bgp_node_match`, the longest match. Junos is unverified: its `show route` reference says only "Display active entries for the specified address or range of addresses", and a `show route <address>` run on a Junos router holding a covering /8 and /24, or a Juniper page that defines the behaviour, settles it" | departs | `show bgp rib` is retired into `show rib`, which inherits the exact IP `SelectByFirstAccepting` order (`longest-match`, `exact`, `prefix`) and keeps `\| limit asn <N>` as an explicit BGP key. On 2026-12-13, Thomas approved extending `show rib`'s `SelectByFirstAccepting` with registered protocol names (`protocol`) as the 4th choice after the three IP forms so `show rib bgp` works as shortcut sugar for `show rib \| limit protocol bgp`, while still refusing peer names, AS numbers, globs, families, communities, and unknown words with explicit `\| limit` fixes (`show rib member-a` -> `show rib bgp \| limit peer member-a`, `show rib 65000` -> `show rib bgp \| limit asn 65000`). After this work the row names `show rib` and documents the 4th `protocol` choice |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command` | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers. `\| where` is post-processing: it filters any answer. So a `\| limit` typed after a view that replaces the command's answer (`\| status`, `\| summary`, `\| count`, or a view of the command's own name, such as VRRP `\| statistics`) is always refused when the pipeline is built, with a problem, a why and the reordered line as its fix, the `\| limit` before the view: `show bgp rib \| status \| limit peer edge1` is refused with the fix `show bgp rib \| limit peer edge1 \| status`. A view's answer is filtered with `\| where` (`show bgp rib \| status \| where peer == edge1`). The rows "The pipe wins" and "A pipe operation works on the answer of the command before it" hold: the `\| limit` is accepted where it narrows the command's data, and the refusal names that line. Thomas said (voice-transcribed): "I am fine to require order limit first status second", then: "for show bgp rib \| status \| limit family ipv4/unicast .. the status output would be passed to limit, if there is a way to apply limit on the keys of the json ok, if not it should have been applied in the other order", then: "that is why I asked you to have the limit declare the keys it can filter so it can be checked when the pipeline is created", then, told that `\| limit` narrows the command's data and `\| where` filters an answer: "correct it is indeed pre vs post processing", and "yes" to the reading this row states. The examples and the refusal's problem and why are the main session's reading, not his words" | departs | The rule holds unchanged and is the reason protocol selection is `\| limit protocol <p>` (pre-processing) rather than a view before `\| limit`: `show rib bgp \| limit peer edge1 \| status` places every `\| limit` before every view, and `show rib bgp \| status \| limit peer edge1` is refused with the reordered fix. The row's examples name `show bgp rib`, so they are reworded to `show rib bgp` in the same work |
| `docs/architecture/cli/output-and-pipes.md` | Why one rich data tree beats fragmented subcommands | owner brief | "Each subject owns its full operational state tree" | agrees | All control-plane route commands consolidate under one subject `show rib`; the page's bullet naming `show bgp rib` is reworded to `show rib` |
| `docs/architecture/cli/output-and-pipes.md` | Lazy server-side evaluation for heavy collections | owner brief | "Heavy child collections (such as `roas` in `show bgp rpki`" | agrees | Bare `show rib` reads Loc-RIB only and never queries BGP/IGP/BMP/static tables; a protocol provider materializes its table only when `\| limit protocol <p>` selects it |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Every engine operation names the message it carries" | agrees | A protocol provider declaration is a Stage 1 registration member, not an engine operation; dispatch uses existing command forwarding |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "a plugin that only an optional dependency edge loads" | agrees | No boot or optional-dependency behavior changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No bus grant changes |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived | "A keyed `\| limit` key that declares a value check completes its value from that declaration: the check is the type of the command's key (`docs/architecture/api/commands.md`, the row on per-command `\| limit` key types), and Tab in the value position offers the values that type accepts, enumerated from the registry its check reads and filtered by the typed prefix (`show bgp \| limit family ipv4<TAB>` offers the registered `ipv4/*` families). The BGP address family, the type of the `family` key of `show bgp` and `show bgp rib`, enumerates the registered families. A key that declares no value check, or whose type no registry enumerates (an IP prefix, an AS number), offers nothing there. Asked whether `show bgp \| limit family ipv4` should newly read as `ipv4/unicast`, Thomas answered (voice-transcribed): "Keep it refused as long as the tab completion offers the autocomplete for the family". Completion of the other types from their registries follows from the per-command key types; it is not part of his answer" | departs | The rule holds unchanged: every shared and protocol-scoped `\| limit` key completes from its declared kind's registry with no hardcoded list in the completer, and `show rib \| limit protocol <TAB>` offers the registered `redistevents` protocol names. The row names `show bgp rib`, so it is reworded to `show rib` / `show rib bgp` in the same work |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | No config display changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `receive > from` list limits who may address a participant" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | No bus filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants" | agrees | The protocol provider registry refuses two owners claiming the same `(command, protocol)` at registration and arbitrates no bus message |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator wrote" | agrees | No bus display changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An origin NLRI that carries an explicit `path-information`" | agrees | No rail selection changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | No role graph changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang we pre-compiled" | agrees | Retired command YANG nodes are removed through normal YANG regeneration |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG cache file is checked in |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventions" | agrees | No key binding changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No config node moves; each protocol provider's hidden RPC YANG lives in that protocol plugin's own module |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD grammar changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin)" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No editor session changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | No editor session verb changes; `show rib`, `show rib rpf`, and `show rib nexthop` are verb-first |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No address-matching config leaf is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that names an empty address group is refused at commit" | agrees | No firewall or policy commit validation changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone in any address list" | agrees | No address list changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted and blocks nobody" | agrees | No blocking-rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | No blocking-rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references by `@name` lives under `policy`, and the firewall keeps none of its own" | agrees | No policy or firewall config definition changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by the form of its entries: `cidr [ ... ]` holds prefixes and bare host addresses" | agrees | No address-group leaf changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other members" | agrees | No address-group reference changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | agrees | No policy group name changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address of the table’s family is refused even beside usable literals or groups" | agrees | No firewall family-compatibility check changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No service ACL matching changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists deny access" | agrees | No service ACL matching changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session requires a confirmed commit with automatic rollback" | agrees | No management-access commit behavior changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No startup pruning changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local IPsec bypass or discard policies" | agrees | No IPsec policy changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No address-group schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No address-group URL changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No address-group modifier changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`. Refuse inversion on an empty placeholder or explicit `none`" | agrees | No address-group inversion changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The token-position rule for operational commands stays unchanged" | agrees | `show rib`, `show rib rpf`, and `show rib nexthop` follow the operational command grammar; scoping stays on `\| limit` and views |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`" | agrees | No config path changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No refresh behavior changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection." | agrees | ExaBGP bridge sends no retired RIB spelling |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB switch changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request `base64`" | agrees | No event format changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress rewriting changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | No chain changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start behavior changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behavior changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Sysrib, BGP, and IGPs keep their startup behavior; an invalid protocol provider registration is refused at Stage 1 as any bad plugin declaration is |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | No boot behavior changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbor retry changes |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No arbitration changes; `sysrib` hardcodes no protocol name and reads `redistevents` and the protocol provider registry |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | `read-only` covers `show rib`, `show rib rpf`, `show rib nexthop`, and every protocol provider as read commands |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No suite selection changes; interoplab checkers convert to `show rib` spellings |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No comparison changes |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4" | agrees | No helper changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass auth changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Login form + session cookie (matching the web UI)" | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No looking-glass auth changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | Looking Glass dispatches `show rib \| limit protocol bgp ...` under the user's identity, authorized on the canonical line (AC-18), with retired profile paths handled per Choice C-1 |
| `docs/architecture/web-interface.md` | Design decisions | derived | "A browser that presents no credential to the web UI" | agrees | No login changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth mode changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No transport changes |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No transport changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "An install of Ze that is not a package lives under /usr/local" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The launcher runs the latest installed version" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Old versions are kept: installing a version removes no other" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "The version commands take the spelling the CLI grammar requires" | agrees | The unified RIB spellings follow the CLI grammar too |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "There is no install.sh" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "Ze does not require root to run" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "A first-release version directory holds ze alone" | agrees | No install change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | derived | "the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No install change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "The short form at the edge of the tree is a screen display only" | agrees | No config printer changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printer changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens a context" | agrees | No editor view changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config list changes |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | No editor change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener" | agrees | No fleet change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "An authorized operator can commit the first or a later version of a declared device’s configuration while it is offline" | agrees | No fleet change |
| `docs/architecture/route-selection.md` | Design decisions | derived | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block" | agrees | No load or next-hop resolution changes; the `connected` plugin registers its `show rib` provider without changing auto-load behavior |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | A Stage 1 protocol provider declaration is pure data returned alongside commands in query mode and starts nothing |
| `docs/architecture/meta/role.md` | Design decisions | derived | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No egress behavior changes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived | "The RIB owes no order between different prefixes it sends together" | agrees | No RIB wire-emission order changes |
| `docs/features/interfaces.md` | Design decisions | derived | "`ze init` claims every discovered device by default" | agrees | No init change |
| `docs/features/interfaces.md` | Design decisions | derived | "`ze init --confirm` takes only an explicit answer" | agrees | No init change |
| `docs/features/interfaces.md` | Design decisions | derived | "or `MigrateInterface` RPC exists" | agrees | No interface command is added |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived | "For a declared device that has never connected" | agrees | No fleet change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "A certificate that cannot be presented never stops ze from starting" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener the operator configures" | agrees | No listener changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting changes; `show rib bgp \| status` answers the same counts |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers" | agrees | No GR config changes |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES carries it" | agrees | No advertisement changes |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard communities" | agrees | No advertisement changes |
| `docs/architecture/update-building.md` | Design decisions | derived | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No encoding changes |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | No rebuild changes |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derived | "When a primary link fails, fib-kernel itself rewrites each protected kernel route" | agrees | No takeover changes; the backup report text updates from `show ospf route fast-reroute` to `show rib ospf \| fast-reroute` |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | derived | "Fast-reroute metrics are split by layer" | agrees | No metric changes |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Static policy groups hold values without per-entry expiry. This applies when policy groups replace firewall table sets." | agrees | No firewall table or policy group changes |
| `docs/architecture/firewall/firewall-domain-group.md` | Design decisions | derived | "Replace `firewall domain-group` with an address group: a list fed by DNS names becomes a member source of `policy address-group`" | agrees | No firewall domain-group or address-group changes; `internal/component/iface` is touched only to align `KernelRoute` JSON keys on `show route` |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze refuses to run VPP unmanaged. When VPP is external, the operator accepts that Ze may terminate and restart it" | agrees | No VPP management changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly" | agrees | No VPP management changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured, Ze continues from where it is" | agrees | No VPP recovery changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | No VPP failure handling changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "One timer: the alive test and the loss declaration use the same time, and a probe missed inside it is not a loss" | agrees | No VPP timer changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the retained pidfd, then wait for the exit proof)" | agrees | No VPP restart changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | ""Recovered" has exactly two forms. (1) Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | No VPP recovery changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP and BGP react)" | agrees | No VPP withdrawal changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings, so it detects the settings and adapts" | agrees | No systemd unit changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Two limits. The alive test and the loss declaration use the same time: a probe missed inside it is not a loss, and a failed alive test is the loss declaration" | agrees | No VPP limit changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Form (1) adopts on the presence of data" | agrees | No VPP adoption changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery" | agrees | No VPP recovery-deadline changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "After a withdrawal Ze keeps retrying recovery with a growing backoff" | agrees | No VPP backoff changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers" | agrees | No VPP timer or withdrawal changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed" | agrees | No VPP socket-owner changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it" | agrees | No VPP packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Ze starts only its own VPP, the one installed with Ze" | agrees | No VPP binary selection changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere" | agrees | No VPP version changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out" | agrees | No appliance image changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "The DEB "built the usual Debian way" of the row "Ze's own VPP build is always installed with Ze" means this: nFPM stays" | agrees | No packaging changes |
| `docs/research/vpp-deployment-reference.md` | Design decisions | derived | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | No VPP release-scope changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line on any command surface (CLI, SSH, web, REST, gRPC, MCP), such as `show rib`, `show rib 10.1.1.1`, `show rib bgp | limit peer edge1 | advertised | json`, `show rib ospf | fast-reroute`, `show rib rpf family ipv4/unicast address 192.0.2.1`, or `show rib nexthop`, entering the daemon dispatcher.
- A protocol plugin declaring a `ProtocolProvider` on `show rib` (in-tree during `init()` or external via Stage 1 `DeclareRegistrationInput`).

### Transformation Path
1. **Registration.** `sysrib` declares `show rib` open to protocol providers, declares `show rib`'s shared `| limit` keys (`protocol`, `family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table`), shared views (`best`, `hidden`, `ecmp`, `status`, `summary`, `count`, `totals`, `histogram`), child commands (`show rib rpf`, `show rib nexthop`) isolated with `RegisterChildBoundary("show rib")`, and `SelectByFirstAccepting` in order `(longest-match, exact, prefix, protocol)`. Each protocol plugin (`bgp`, `bmp`, `ospf`, `isis`, `static`, `connected`, or a third-party plugin) registers a `ProtocolProvider` naming `(command="show rib", protocol=<redistevents name>, hiddenCommand=<plugin RPC>, extraLimitKeys, extraViews, supportedFamilies)`. The registry refuses: (a) a duplicate provider for `(command, protocol)`, (b) a protocol name colliding with a child command or view of `show rib`, (c) an extra view colliding with a child command of `show rib` or an unoverridable generic pipe, (d) a hidden command the plugin does not declare, (e) a command not open to protocol providers, and (f) any protocol-provider name outside 1..64 characters. Refusals happen at Stage 1 for external plugins and at registration for compiled-in ones, with a problem, a why, and a fix.
2. **Tail judgment (`CanonicalLine`).** For a line starting with `show rib`:
   - If the next token is a registered child command (`rpf`, `nexthop`), dispatch stops at that child path.
   - Else if the single trailing word names a shared view of `show rib` (`best`, `hidden`, `ecmp`, `status`, `summary`, `count`, `totals`, `histogram`), rewrite to `show rib | <view>`.
   - Else if a single trailing word is accepted by `SelectByFirstAccepting` in order (IP address -> `| limit longest-match`, CIDR prefix -> `| limit exact`, IP prefix fragment -> `| limit prefix`, registered protocol name -> `| limit protocol`), rewrite to `show rib | limit <key> <value>` prepended before any piped stages the operator typed.
   - Else if the trailing words match a retired spelling (`candidates`), refuse with the exact fix (`show rib` / `show rib <prefix>`).
   - Else refuse with a problem, a why, and the explicit `| limit` fix (`show rib member-a` -> `show rib bgp | limit peer member-a`, `show rib 65000` -> `show rib bgp | limit asn 65000`, `show rib bgp 10.1.1.1` -> `show rib bgp | limit longest-match 10.1.1.1`).
3. **Pipeline partition and validation (`pipe_partition.go`).** Inspect the canonical pipeline:
   - Enforce `| limit` before views (2026-12-12): any `| limit` after a view (`| best`, `| advertised`, `| status`, `| summary`, `| fast-reroute`, etc.) is refused with the reordered line as its fix.
   - Check `| limit protocol <p>`:
     - Reject conflicting protocol values (e.g., `| limit protocol bgp | limit protocol ospf`) with a problem, a why, and a fix.
     - If `<p>` has a registered `ProtocolProvider` on `show rib`, merge `<p>`'s `ExtraLimitKeys` and `ExtraViews` into the active operation set and narrow `| limit family` to `<p>`'s supported canonical families when declared.
     - If `<p>` has no provider (or no `| limit protocol` was given), keep only `show rib`'s shared keys and views. Any key or view declared exclusively by another protocol provider is refused naming the owning protocol as fix (e.g., `show rib | limit peer edge1` -> fix: `show rib bgp | limit peer edge1`; `show rib ospf | limit community 65000:1` -> fix: `show rib bgp | limit community 65000:1`).
   - Validate every `| limit` value against its declared value kind before dispatch.
4. **Authorization.** Authorize the line on its canonical pipe form (`show rib | limit protocol bgp ...`, `show rib | best`, etc.) before internal provider forwarding, so `show rib bgp` and `show rib | limit protocol bgp` meet the exact same authorization rules (AC-18). Direct operator invocation of any provider's hidden RPC is refused with the `show rib <proto>` fix (AC-11).
5. **Dispatch.**
   - If `| limit protocol <p>` resolved to a registered `ProtocolProvider`, `Dispatcher` forwards the command-owned pipeline stages to that provider's hidden RPC via `ForwardToPlugin` (DirectBridge in-process, RPC when forked).
   - Otherwise (bare `show rib`, or `| limit protocol <p>` for a registered `redistevents` protocol without its own provider), `Dispatcher` runs `sysrib`'s handler (on its forked route view when `sysrib` is forked).
6. **Unified answer and residual generic pipes.** Every row-returning handler emits the unified named envelope `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}` with flat one-row-per-path entries carrying core fields (`prefix`, `family`, `protocol`, `selected`, `next-hop`, `interface`, `distance`, `metric`, `age`, `table`, `route-type`, `hidden`, `hidden-reason`, `ecmp-paths`) and protocol-specific fields nested under `attributes`. Residual generic pipe stages (`| where`, `| sort`, `| select`, `| hide`, `| first`, `| count`, `| resolve`, `| origin`, `| json`, `| yaml`, `| ndjson`, `| save`) run uniformly over `routes` with nested `attributes` lookup.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Plugin -> engine, Stage 1 registration | New `ProtocolProviders` member on `pkg/plugin/rpc.DeclareRegistrationInput` (exposed through `pkg/plugin/sdk`), validated by `internal/component/plugin/server` Stage 1 checks | No |
| Engine -> plugin, provider dispatch | `pluginserver.Dispatcher.ForwardToPlugin` forwards command-owned `show rib` pipeline stages to the provider's hidden RPC (in-process or forked) | No |
| Plugin <-> plugin, internal senders | `bgp-bmp`, `bgp-cmd-peer`, `lg`, `api/rest`, `flowspec-firewall` dispatch canonical `show rib \| limit protocol <p> ...` commands instead of retired paths | No |

### Changed-Wire Census

**Search evidence:** On 2026-12-11 and 2026-12-13, searched `internal`, `cmd`, `pkg`, `test`, `docs`, and `demos` for `"show bgp rib`, `"show rib`, `show ospf route`, `show ospf ipv6 route`, `show isis route`, `"show static`, `"show nexthop-table`, `"show ecmp-groups`, and `KernelRoute`. Positive controls: `internal/component/bgp/plugins/cmd/rib/rib.go` (`cmdRibShow`) and `internal/component/lg/handler_api.go` (`cmdRIBReceived`). Counts across `test docs internal cmd demos`: `show bgp rib` in 458 files, `show rib` in 110 (47 `show rib candidates`), `show ospf route` in 29, `show isis route` in 35, `show static` in 25.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Command path `show bgp rib` | writer | `internal/component/bgp/plugins/cmd/rib/rib.go` `cmdRibShow`, `registerPipeFilters`; `internal/component/bgp/plugins/rib/rib_commands.go` `cmdShowRIB` | Registers the operator path, pipes, and handler | Deleted as operator path; serves as the `bgp` protocol provider's hidden RPC (`request bgp rib query-routes`) on `show rib` |
| Command path `show bgp rib` | reader | `internal/component/lg/handler_api.go` (`cmdRIBReceived`, `cmdRIBSent`, `cmdRIBBestFamily`, `cmdRIBBMPPeer`), `internal/component/api/rest/server.go`, `internal/component/bgp/plugins/bmp/cmd_show_view.go` (`branchRIB`), `internal/plugins/flowspec-firewall/register_tables.go`, `internal/chaos/inprocess/state_checker.go` (`CheckLiveRIB`), `internal/plugins/help/help_ai.go`, `internal/component/bgp/plugins/adj_rib_in/rib.go`, `internal/component/bgp/plugins/cmd/peer/summary.go` (`fetchRIBSummary`), `internal/component/bgp/plugins/cmd/peer/show_bgp_retired.go`, `internal/component/bgp/plugins/rib/rib_inject.go` (`refuseProtocolScope`), `internal/component/mcp/tools.go`, `internal/le/cli/dispatch/selftest.go`, `internal/le/interoplab/bgp/`, `internal/le/site/terminaldemo/`, `internal/test/fixture/`, `test/`, `docs/`, `demos/` | 458 files dispatching or naming `show bgp rib` | Converted by script to `show rib bgp` / `show rib \| limit protocol bgp` (and `show rib bmp` for BMP) in the same work |
| Command path `show bgp rib rpf` | writer | `internal/component/bgp/plugins/cmd/rib/rib.go`, `internal/component/bgp/plugins/rib/rib_commands.go` (`rpfLookup`) | Registers and serves `show bgp rib rpf` | Deleted from BGP; moved to `sysrib` as `show rib rpf`; `show bgp rib rpf` becomes a retired spelling fixing to `show rib rpf` |
| Command path `show bgp rib rpf` | reader | CLI/API operators, tests, fixtures, docs invoking `show bgp rib rpf` | References to `show bgp rib rpf` | Converted to `show rib rpf` |
| Command path `show rib` | writer | `internal/component/sysrib/register.go` `commandDecls`, `internal/component/sysrib/sysrib.go` `showRIB`, `internal/component/sysrib/candidates.go` | Declares and serves `show rib` | Reshaped to emit all Loc-RIB candidate paths flat in `{"routes": [...]}` with `selected`/`hidden`; selected-only moves to `\| best` |
| Command path `show rib` | reader | `internal/le/test/netlab/live_diagnostics.go`, tests, fixtures, docs reading `show rib` | 63 non-candidates files | Converted to `show rib \| best` where selected-only rows are expected and updated to read the `routes` envelope |
| Command path `show rib candidates` | writer | `internal/component/sysrib/register.go` `commandDecls`, `internal/component/sysrib/candidates.go` `candidatesPipeDecls` | Declares and serves `show rib candidates` | Deleted; `candidates` becomes a retired spelling of `show rib` |
| Command path `show rib candidates` | reader | `internal/component/policy/doctor.go` `hidesNextHopDiagnostic`, `internal/le/interoplab/bgp/check_rib_candidates_predicate.go`, tests, docs | 47 files | Converted to `show rib` / `show rib <prefix>` |
| Command paths `show nexthop-table`, `show ecmp-groups` | writer | `internal/component/sysrib/register.go` `commandDecls`, `internal/component/sysrib/sysrib.go` | Declares and serves both root commands | Retired via `spec-cli-retired-command-hint`; replaced by `show rib nexthop` and `show rib \| ecmp` |
| Command paths `show nexthop-table`, `show ecmp-groups` | reader | CLI/API operators, tests, fixtures, docs | References to `show nexthop-table` and `show ecmp-groups` | Converted to `show rib nexthop` and `show rib \| ecmp` |
| Command paths `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route` | writer | `internal/plugins/ospf/cmd_show.go`, `internal/plugins/ospf/cmd_pipes.go`, `internal/plugins/ospf/instance_snapshots.go` | Registers and serves OSPFv2/OSPFv3 route commands | Deleted as operator paths; served via `ospf` protocol provider on `show rib` (`show rib ospf`, `show rib ospf \| limit family ipv6/unicast`, `show rib ospf \| fast-reroute`); `route` and `ipv6 route` become retired spellings on `show ospf` |
| Command paths `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route` | reader | `internal/le/test/netlab/live_diagnostics.go`, `internal/plugins/fib/kernel/backup_report.go` `fibBackupDiagnosticCode`, `internal/le/site/terminaldemo/`, tests, docs | 29 files | Converted to `show rib ospf ...` |
| Command path `show isis route` | writer | `internal/plugins/isis/cmd_show.go`, `internal/plugins/isis/show_views.go` | Registers and serves `show isis route` | Deleted as operator path; served via `isis` protocol provider on `show rib`; `route` becomes a retired spelling on `show isis` |
| Command path `show isis route` | reader | `internal/le/test/netlab/live_diagnostics.go`, `internal/le/site/terminaldemo/`, tests, docs | 35 files | Converted to `show rib isis ...` with canonical `ipv4/unicast` / `ipv6/unicast` families |
| Command path `show static` | writer | `internal/plugins/static/register.go` `commandDecls`, `showRoutes`; `internal/plugins/static/register_shapes.go` | Registers and serves `show static` | Deleted as operator path (retired via `spec-cli-retired-command-hint`); served via `static` protocol provider on `show rib` (`show rib static`, `show rib static \| skipped`) |
| Command path `show static` | reader | CLI/API operators, tests, fixtures, docs | 25 files | Converted to `show rib static` |
| Connected route table (`show rib connected`) | writer | `internal/plugins/connected/connected.go` `routeObserver` | Holds connected interface prefixes with no command today | Registers `connected` protocol provider on `show rib` with hidden RPC emitting unified `routes` rows |
| Connected route table (`show rib connected`) | reader | CLI/API operators and tests invoking `show rib connected` / `show rib \| limit protocol connected` | New operator query surface | Consumes unified `routes` envelope |
| Command path `show route` payload (`KernelRoute`) | writer | `internal/component/iface/cmd/show_route.go` `KernelRoute` | Emits `destination`, `nexthop`, `device` JSON keys | Renamed to `prefix`, `next-hop`, `interface` to match `show rib` core field names |
| Command path `show route` payload (`KernelRoute`) | reader | CLI/API operators, tests, fixtures, docs reading `show route` JSON | Consumers of `KernelRoute` JSON keys | Converted from `destination`/`nexthop`/`device` to `prefix`/`next-hop`/`interface` |
| Stage 1 protocol provider declaration | writer | `pkg/plugin/rpc`, `pkg/plugin/sdk`, every protocol plugin declaring a `show rib` provider | New `ProtocolProviders` field on registration input | Added |
| Stage 1 protocol provider declaration | reader | `internal/component/plugin/server` Stage 1 validation, `internal/component/command` protocol provider registry | New validator and registry reader | Added, refusing invalid or colliding declarations |

### Integration Points
- `command.SelectByFirstAccepting` on `show rib`: `(longest-match, exact, prefix, protocol)`.
- `command.RegisterProtocolProvider` / `RegisterPluginProtocolProviders`: protocol-scoped keys, views, supported families, and hidden RPC registration.
- `command.partitionPipeChain`: merges active protocol provider's keys/views when `| limit protocol <p>` is present; enforces `| limit` before views; refuses unqualified or mismatched protocol-only keys/views with exact fixes.
- `pluginserver.Dispatcher`: authorizes on canonical pipe form, refuses direct operator calls to hidden provider RPCs, and forwards provider queries via `ForwardToPlugin`.
- Completer and help: bare `show rib | limit <TAB>` shows shared keys only; `show rib bgp | limit <TAB>` and `show rib | limit protocol bgp | limit <TAB>` show shared + BGP keys; `show rib bgp | <TAB>` shows shared + BGP sugar views; `show rib <TAB>` offers child commands (`rpf`, `nexthop`), shared views (`best`, `hidden`, `ecmp`, `status`, `summary`), and registered protocol names from `redistevents`.
- Hiding-word config warning: derives warned words from both child commands and retired spellings in the command registry.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every query passes through `CanonicalLine`, `partitionPipeChain`, canonical authorization, and `Dispatcher` (`ForwardToPlugin` or `sysrib`) |
| No unintended coupling (components stay isolated) | Yes | `sysrib` and `command` import zero protocol plugins and hardcode zero protocol names; protocol plugins name `show rib` only in their provider declaration |
| No duplicated functionality (extends existing, does not recreate) | Yes | Existing Mechanisms: reuses `SelectByFirstAccepting`, `partitionPipeChain`, `ForwardToPlugin`, `RegisterRetiredSpellings`, `RegisterChildBoundary`, `redistevents`, and each protocol's existing table producer |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Control-plane command answers only; no hot-path packet/UPDATE processing touched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Each protocol registers its own `ProtocolProvider` (in-tree or Stage 1 external); a build without `ze_bgp`, `ze_ospf`, or `ze_isis` simply has no provider for that protocol |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes, to prove at review | Searched: `sysrib` `routeViewCommandHandler` (knows only `show rib`, `show rib rpf`, `show rib nexthop`, and its own shared views — zero protocol names), `pipe_partition.go` (reads protocol provider registry), completer (reads protocol provider registry and `redistevents`), help catalog (reads protocol provider registry), `help_ai.go` (hand prose updated), MCP tool grouping (derived from registry) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No registered protocol name in `redistevents` collides with a `show rib` child (`rpf`, `nexthop`), a `show rib` shared view (`best`, `hidden`, `ecmp`, `status`, `summary`, `count`, `totals`, `histogram`), or an IP address/CIDR/fragment | Read `internal/core/redistevents/registry.go` and production `RegisterProtocol` calls (`bgp`, `bmp`, `ospf`, `isis`, `static`, `connected`, `kernel`, `as112`, `ipsec`, `l2tp`, `pppoe`, `rsvpte`) | A protocol name would be shadowed by a child, view, or IP fragment | Registration-time collision check (AC-7) and unit test covering all production protocol names | unvalidated |
| A-2 | Moving `rpfLookup` from `bgp-rib` to `sysrib` works with no BGP dependency | Read `internal/component/bgp/plugins/rib/rib_commands.go` (`rpfLookup` queries `loc.LPM(fam, addr)`) | RPF lookup would need BGP-only state | Unit test of `show rib rpf` in a build without `ze_bgp` (AC-15) | unvalidated |
| A-3 | `spec-cli-command-rationalization-families` and `spec-cli-retired-command-hint` land before this spec begins implementation | Depends metadata row | Pipe declarations or whole-command retirement hints would conflict or be missing | Depends row checked before claiming this spec | unvalidated |
| A-4 | Unifying all row-returning `show rib` answers under `{"routes": [...], ...}` with flat one-row-per-path rows and nested `attributes` requires updating existing JSON test expectations in the same commit | `ai/META-DECISIONS.md` ("Ze is pre-release": convert every user in the repository in the same work) | Unconverted tests or internal callers (`lg`, `api/rest`, `netlab`) would read old keys (`best-path`, bare arrays, `destination`/`nexthop`/`device`) | AC-12 + `./le cli dispatch check` + converted suites | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | High blast radius (458+ files naming retired route paths and old JSON keys) causes missed internal senders or stale docs | `./le cli dispatch check` red, or `.ci` test refused with retired-spelling fix | Convert with a scripted pass (`ai/META-DECISIONS.md`), keep every retired spelling returning its exact replacement, and run `./le cli dispatch check` and `git grep` checks |
| R-2 | `SelectByFirstAccepting` ambiguity between an IP fragment (e.g., hex IPv6 start) and a protocol name or non-IP word | Unit tests for `fe80`, `dead`, `bgp`, `10.0.`, `2001:db8:` | Keep the existing strict IP-fragment grammar (IPv6 fragment requires `:`, IPv4 fragment requires digits/dot/slash); registered protocol names are checked only after all three IP kinds reject the token |
| R-3 | Protocol-only `\| limit` key or sugar view leaks into bare `show rib` or another protocol's pipeline | `TestProtocolScopedKeyRefusedWithoutProtocol` / `TestProtocolScopedKeyRefusedForWrongProtocol` | `pipe_partition.go` merges a provider's keys/views only when `\| limit protocol <p>` matches that provider, and refuses otherwise naming the owning protocol |
| R-4 | Removing `show bgp rib` silences the config warning for a BGP peer named `rib` | `TestObjectNamedLikeRetiredWordWarned` (AC-17) | Widen the hiding-word warning derivation to include retired-spelling words from the command registry |
| R-5 | An authorization rule naming a retired path (`deny show bgp rib`) stops matching once the command is `show rib \| limit protocol bgp` | `TestAuthzEntryNamingRetiredSpelling` (AC-19) | Canonical-line authorization (AC-18) plus Choice C-1 |
| R-6 | A third-party plugin registers a colliding protocol provider or tries to claim a `show rib` child/view name | `TestProtocolProviderRegistrationRefusals` (AC-7) | Refuse at Stage 1 with problem/why/fix; first owner keeps the slot |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Operator route-inspection commands, Looking Glass, REST family routes, BMP route view, flowspec-firewall table lookup, `show bgp` route-count overview, policy/FIB doctor hints, and tests reading route JSON. No BGP/IGP wire protocol, Loc-RIB arbitration, or forwarding-plane programming changes |
| How is it reverted? | Standard git revert of the implementation commit; no persisted configuration or on-disk storage format changes (except authz profile migration if Choice C-1(a) refuses stale entries) |
| Who else touches this path? | `spec-cli-command-rationalization-families`, `spec-cli-retired-command-hint`, `spec-show-bgp-rib-best-row-top-level-fields`, Looking Glass, REST API, and all protocol plugins |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib bgp \| limit peer <peer> \| received` on CLI | -> | `SelectByFirstAccepting` -> `\| limit protocol bgp`, `partitionPipeChain` merging BGP provider, `Dispatcher.ForwardToPlugin` -> BGP hidden RPC | `test/plugin/show-rib-bgp-provider.ci` |
| `show rib` bare and `show rib 10.0.0.1` | -> | `sysrib` flat candidate rows in `routes` envelope and `\| limit longest-match` | `test/plugin/show-rib-every-path.ci` |
| `show rib \| best`, `show rib \| hidden`, `show rib \| ecmp` | -> | `sysrib` shared views on `show rib` | `test/plugin/show-rib-shared-views.ci` |
| `show rib rpf` and `show rib nexthop` | -> | `sysrib` child commands (`RegisterChildBoundary("show rib")`) | `test/plugin/show-rib-children.ci` |
| `show rib ospf`, `show rib ospf \| fast-reroute`, `show rib isis`, `show rib static`, `show rib connected` | -> | Protocol providers for OSPF, IS-IS, static, connected | `test/ospf/show-rib-ospf-provider.ci`, `test/isis/show-rib-isis-provider.ci`, `test/plugin/show-rib-static-connected.ci` |
| External plugin declaring `ProtocolProviders` at Stage 1 | -> | Stage 1 validator and `command.RegisterPluginProtocolProviders` | `TestStage1ProtocolProviderDeclared` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Bare `show rib` with BGP, OSPF, static, and connected paths for one prefix (including a hidden path) | Returns `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}` with one flat row per Loc-RIB candidate path carrying `prefix`, `family` (canonical `ipv4/unicast`), `protocol`, `selected`, `next-hop`, `interface`, `distance`, `metric`, `age`, `table`, `route-type`, `hidden`, `hidden-reason`, `ecmp-paths`. `\| where protocol == ospf` and `\| sort distance` operate directly on rows | Only BGP's winning CIDR path appears in bare `show rib` (Loc-RIB); non-best and non-CIDR BGP paths appear under `show rib bgp` |
| AC-2 | `show rib \| best`, `show rib best`, `show rib \| hidden`, `show rib \| ecmp` | `\| best` (and one-word `best`) returns only `selected == true` winners in the unified `routes` envelope; `\| hidden` returns only `hidden == true` paths with `hidden-reason`; `\| ecmp` returns ECMP multipath routes with `ecmp-paths` | None |
| AC-3 | `show rib bgp` and `show rib \| limit protocol bgp` with every BGP `\| limit` key (`peer`, `family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `next-hop`, `table`, `origin`, `rpki`, `stale`) and sugar view (`\| received`, `\| advertised`, `\| sent-received`, `\| best`, `\| candidates`, `\| reason`, `\| adj-rib-in`, `\| pre-policy`, `\| status`, `\| summary`, `\| count`, `\| totals`, `\| histogram`) | Both spellings produce identical output; bare `show rib bgp` defaults to `received`; every row view (including `\| best`) emits the unified `routes` envelope with top-level core fields and BGP attributes nested under `attributes` reachable by `\| where`, `\| select`, `\| resolve`, `\| origin`; `\| sent` follows Choice C-2 | None |
| AC-4 | `show rib ospf`, `show rib ospf \| limit family ipv6/unicast`, `show rib ospf \| fast-reroute`, `show rib isis`, `show rib isis \| limit family ipv6/unicast`, `show rib static`, `show rib static \| skipped`, `show rib connected`, `show rib bmp` | Each dispatches to its protocol provider, emits the unified `routes` envelope with canonical `family` values (`ipv4/unicast`, `ipv6/unicast`, ...), shared top-level core fields, and protocol-specific fields under `attributes`. `show rib ospf \| limit family ipv6` is refused with fix `show rib ospf \| limit family ipv6/unicast` | None |
| AC-5 | `show rib 10.1.1.1`, `show rib 10.0.0.0/24`, `show rib 10.0.`, `show rib 2001:db8:`, `show rib bgp`, `show rib member-a`, `show rib 65000`, `show rib bgp 10.1.1.1` | `SelectByFirstAccepting` rewrites single words in order: `10.1.1.1` -> `\| limit longest-match 10.1.1.1`, `10.0.0.0/24` -> `\| limit exact 10.0.0.0/24`, `10.0.` / `2001:db8:` -> `\| limit prefix ...`, `bgp` -> `\| limit protocol bgp`. `show rib member-a` is refused with fix `show rib bgp \| limit peer member-a`; `show rib 65000` with fix `show rib bgp \| limit asn 65000`; two bare words `show rib bgp 10.1.1.1` with fix `show rib bgp \| limit longest-match 10.1.1.1` | None |
| AC-6 | `show rib bgp \| status \| limit peer edge1`, `show rib bgp \| advertised \| limit peer edge1`, `show rib \| limit peer edge1`, `show rib ospf \| limit community 65000:1`, `show rib \| limit protocol bgp \| limit protocol ospf` | Each is refused at pipeline partition with a problem, a why, and the exact fix: `\| limit` after a view reorders `\| limit` before the view; unqualified or mismatched protocol-only keys/views name the owning protocol (`show rib bgp \| limit peer edge1`, `show rib bgp \| limit community 65000:1`); conflicting `\| limit protocol` values name bare `show rib` / `\| where` | `show rib 10.1.1.1 \| limit protocol bgp` and `show rib bgp \| limit longest-match 10.1.1.1` are both valid because both are pre-processing `\| limit` stages |
| AC-7 | Duplicate `(show rib, bgp)` provider, provider named like a child (`rpf`/`nexthop`) or shared view (`best`), provider extra view named like a child (`rpf`/`nexthop`), provider naming an undeclared hidden RPC, or provider on a command not open to providers | Refused at Stage 1 (external plugin) or registration (in-tree) with problem, why, and fix; first owner keeps the slot | None |
| AC-8 | Build without `ze_bgp`: `show rib bgp`, `show rib \| limit protocol bgp`, `show rib`, `show rib \| best`, `show rib rpf` | `show rib bgp` and `show rib \| limit protocol bgp` are refused by the `route-protocol` kind listing the registered protocols in this build; `show rib`, `show rib \| best`, `show rib \| limit protocol <registered>`, `show rib rpf`, and `show rib nexthop` all succeed | None |
| AC-9 | Retired spellings: `show bgp rib`, `show bgp rib 192.0.2.0/24`, `show bgp rib \| best`, `show bgp rib rpf`, `show rib candidates`, `show rib candidates 10.0.0.0/24`, `show nexthop-table`, `show ecmp-groups`, `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route`, `show isis route`, `show static` | Each is refused with a problem, a why, and its exact `show rib` replacement (carrying valid typed words and trailing pipe stages into the fix, and using a placeholder when a word fails its kind check per the 2026-12-10 ruling) | None (no-layering: zero retired spellings execute) |
| AC-10 | `show rib \| limit protocol <TAB>`, `show rib \| limit <TAB>`, `show rib bgp \| limit <TAB>`, `show rib bgp \| <TAB>`, `show rib ospf \| limit family <TAB>` | Bare `show rib \| limit <TAB>` shows only shared keys; `show rib \| limit protocol <TAB>` enumerates `redistevents` protocol names; `show rib bgp \| limit <TAB>` adds BGP keys; `show rib bgp \| <TAB>` adds BGP sugar views; `show rib ospf \| limit family <TAB>` offers OSPF's canonical supported families (`ipv4/unicast`, `ipv6/unicast`) | None |
| AC-11 | Operator directly types any protocol provider's hidden RPC (e.g., `request bgp rib query-routes`) | Refused with problem, why, and fix `show rib bgp` (internal dispatcher forwarding and plugin-to-plugin plumbing remain allowed) | None |
| AC-12 | Every internal sender, test, interoplab checker, fixture, terminal demo, and doc in the Changed-Wire Census (`lg`, `api/rest`, `bmp`, `cmd/peer`, `flowspec-firewall`, `chaos`, `policy/doctor`, `fib/kernel/backup_report`, `help_ai`, `mcp`, `netlab`) | Converted to the `show rib` spellings and unified `routes` envelope; `./le cli dispatch check` passes and every converted test suite passes | Retired-spelling declarations themselves necessarily cite the retired words they refuse |
| AC-13 | `show route` (`KernelRoute`) JSON output | Emits `prefix`, `next-hop`, `interface` (replacing `destination`, `nexthop`, `device`), while `show route` / `show route lookup` and `show fib *` remain separate commands | None |
| AC-14 | `show rib rpf family ipv4/unicast address 192.0.2.1` and `show rib nexthop` | Both execute in `sysrib` (including builds without `ze_bgp`), isolated from `show rib`'s pipe filters via `RegisterChildBoundary("show rib")` | None |
| AC-15 | Protocol provider runs in a forked plugin process, and `sysrib` runs forked | `show rib`, `show rib bgp`, `show rib ospf`, `show rib isis`, `show rib static`, and `show rib connected` return identical JSON to in-process mode | None |
| AC-16 | `show rib \| limit covering 10.1.1.1` and `show rib \| limit longer 10.0.0.0/8` (on bare `show rib` and protocol providers) | `covering` returns all covering prefixes; `longer` returns all more-specific prefixes contained in `10.0.0.0/8` | None |
| AC-17 | Config with a BGP peer named `rib` | Commit succeeds and warns, naming `show bgp \| limit peer rib` because `show bgp rib` is a retired spelling | Stays a warning, never a refusal |
| AC-18 | Authorization profile allows `show rib` and denies `show rib \| limit protocol bgp`; operator runs `show rib bgp`, `show rib \| limit protocol bgp`, `show rib bgp \| advertised` | All three are refused by the deny rule because authorization runs on the canonical pipe line (`show rib \| limit protocol bgp ...`), while bare `show rib` and `show rib \| best` remain allowed | None |
| AC-19 | Authorization profile contains an entry naming a retired command (`deny show bgp rib`) | Handled per Choice C-1 so no deny rule silently fails open | Per Choice C-1 |
| AC-20 | Every error fix, doctor hint, help text, and MCP tool schema across the tree | Names only living `show rib` spellings and zero retired spellings (except retired-spelling declarations) | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Checks why `10.1.1.1` uses OSPF instead of BGP | `show rib 10.1.1.1` -> `SelectByFirstAccepting` -> `show rib \| limit longest-match 10.1.1.1` -> `sysrib` returns all Loc-RIB candidates for the longest-matching prefix with `selected` and `hidden` marked | `test/plugin/show-rib-every-path.ci` |
| 2 | Inspects routes advertised to BGP peer `edge1` | `show rib bgp \| limit peer edge1 \| advertised` -> `show rib \| limit protocol bgp \| limit peer edge1 \| advertised` -> `partitionPipeChain` merges BGP provider -> `ForwardToPlugin` -> `bgp-rib` | `test/plugin/show-rib-bgp-provider.ci` |
| 3 | Inspects OSPFv3 routes and TI-LFA backups | `show rib ospf \| limit family ipv6/unicast` and `show rib ospf \| fast-reroute` -> `ospf` provider -> unified `routes` envelope | `test/ospf/show-rib-ospf-provider.ci` |
| 4 | Inspects skipped static routes and connected prefixes | `show rib static \| skipped` and `show rib connected` -> `static` and `connected` providers -> unified `routes` envelope | `test/plugin/show-rib-static-connected.ci` |
| 5 | Queries Looking Glass birdwatcher API for a neighbor | LG dispatches `show rib \| limit protocol bgp \| limit peer <peer> \| received` under the user's RBAC profile | Converted LG `.ci` tests |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestShowRibSelectByFirstAccepting` | AC-5: IP address -> `longest-match`, CIDR -> `exact`, fragment -> `prefix`, protocol name -> `protocol`, unknown/peer/ASN/two-word refusals with exact fixes | |
| `TestProtocolProviderPipelinePartition` | AC-6: protocol-scoped key/view merging, `\| limit` before views refusal with reordered fix, unqualified/mismatched key/view refusal naming owning protocol, conflicting `\| limit protocol` refusal | |
| `TestProtocolProviderRegistrationRefusals` | AC-7: duplicate `(command, protocol)`, child/view name collision, undeclared hidden RPC, command not open to providers, Stage 1 bounds | |
| `TestProtocolProviderCompletion` | AC-10: bare vs protocol-scoped Tab completion of `\| limit` keys, protocol names, supported families, and sugar views | |
| `TestShowRibUnifiedEnvelopeAndFlatRows` | AC-1, AC-2, AC-16: flat one-row-per-path `routes` envelope, `\| best`, `\| hidden`, `\| ecmp`, `\| limit covering`, `\| limit longer` | |
| `TestShowRibWithoutBGPBuild` | AC-8, AC-14: `route-protocol` kind, `show rib`, `show rib \| best`, `show rib rpf`, `show rib nexthop` work without `ze_bgp`; `show rib bgp` refused listing registered protocols | |
| `TestRetiredRoutingTableSpellings` | AC-9: every retired spelling refuses with exact replacement, typed-word validation, and carried trailing pipes | |
| `TestProviderHiddenRPCRefusedWhenTyped` | AC-11: direct operator call to hidden provider RPC refused with `show rib <proto>` fix | |
| `TestStage1ProtocolProviderDeclared` | External plugin Stage 1 declaration registers and validates cleanly | |
| `TestObjectNamedLikeRetiredWordWarned` | AC-17: BGP peer named `rib` keeps commit warning | |
| `TestProtocolProviderAuthorizedOnCanonicalLine` | AC-18: `show rib bgp`, `show rib \| limit protocol bgp`, and `show rib bgp \| advertised` hit one canonical deny entry | |
| `TestAuthzEntryNamingRetiredSpelling` | AC-19 per Choice C-1 | |
| `TestShowRouteKernelRouteKeys` | AC-13: `show route` emits `prefix`, `next-hop`, `interface` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Protocol provider name length in Stage 1 declaration | 1-64 (same bound as `validatePipeDecls`) | 64 | 0 (empty) | 65 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-every-path` | `test/plugin/` | AC-1, AC-5, AC-16, story 1 | |
| `show-rib-shared-views` | `test/plugin/` | AC-2 (`best`, `hidden`, `ecmp`, `status`, `summary`, `count`) | |
| `show-rib-children` | `test/plugin/` | AC-14 (`show rib rpf`, `show rib nexthop`) | |
| `show-rib-bgp-provider` | `test/plugin/` | AC-3, AC-5, AC-11, story 2 | |
| `show-rib-bgp-provider-forked` | `test/plugin/` | AC-15 (forked `bgp-rib` and forked `sysrib`) | |
| `show-rib-ospf-provider` | `test/ospf/` | AC-4, story 3 | |
| `show-rib-isis-provider` | `test/isis/` | AC-4 | |
| `show-rib-static-connected` | `test/plugin/` | AC-4, story 4 | |
| `show-rib-retired-spellings` | `test/ui/` | AC-9, AC-6 | |
| `bgp-peer-named-rib-warned` | `test/parse/` | AC-17 | |
| Converted LG, REST, BMP, and `show route` tests | existing locations | AC-12, AC-13, story 5 | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes. Interoplab checkers that invoke retired spellings are converted (AC-12) and remain green.

## Subsystems changed
- `internal/component/command` - protocol provider registry, collision checks, `show rib` protocol-scoped `partitionPipeChain` merging and refusals, completer and help integration, hiding-word warning widening to retired spellings
- `internal/component/plugin/server` - Stage 1 validation and registration of `ProtocolProviders`, direct-invocation refusal for hidden provider RPCs, canonical-line authorization, provider forwarding in `Dispatcher`
- `pkg/plugin/rpc` - `ProtocolProviders` Stage 1 declaration member
- `pkg/plugin/sdk` - SDK builder/helper for external plugins to declare `show rib` protocol providers
- `internal/component/sysrib` - unified `routes` envelope and flat candidate rows on bare `show rib`, shared `| limit` keys and views (`best`, `hidden`, `ecmp`, `status`, `summary`, `count`, `totals`, `histogram`), `SelectByFirstAccepting(longest-match, exact, prefix, protocol)`, `route-protocol` / IP / canonical `route-family` value kinds, `show rib rpf` and `show rib nexthop` children, retiring `show rib candidates`, `show nexthop-table`, `show ecmp-groups`
- `internal/component/bgp/plugins/cmd/rib` - register `bgp` (and `bmp`) protocol provider on `show rib`, delete `show bgp rib` and `show bgp rib rpf` operator paths
- `internal/component/bgp/plugins/cmd/peer` - retire `rib` (and `rib rpf`) on `show bgp`, update other retired-spelling fixes and `fetchRIBSummary` dispatch
- `internal/component/bgp/plugins/rib` - serve hidden BGP/BMP query RPC, unify `| best` envelope (`routes` instead of `best-path`), remove `rpfLookup` (moved to `sysrib`), update refusal/fix texts
- `internal/component/bgp/plugins/adj_rib_in` - update help text of hidden plumbing commands
- `internal/component/bgp/plugins/bmp` - convert `branchRIB` dispatch to `show rib bmp` / `show rib | limit protocol bmp`
- `internal/component/bgp/plugin` - delete moved value-kind registrations now owned by `sysrib`
- `internal/component/iface` - align `KernelRoute` JSON keys on `show route` to `prefix`, `next-hop`, `interface`
- `internal/component/mcp` - update example command in tool schema
- `internal/component/lg` - convert LG queries to `show rib | limit protocol bgp ...` and `show rib | limit protocol bmp ...`
- `internal/component/api/rest` - convert REST family convenience routes
- `internal/component/policy` - update `hidesNextHopDiagnostic` doctor fix text
- `internal/plugins/ospf` - register `ospf` protocol provider (OSPFv2 + OSPFv3 under canonical `family`, `| fast-reroute`), emit unified `routes` envelope with `attributes`, delete `show ospf route*` and `show ospf ipv6 route`, add retired spellings on `show ospf`
- `internal/plugins/isis` - register `isis` protocol provider with canonical `family`, emit unified `routes` envelope with `attributes`, delete `show isis route`, add retired spelling on `show isis`
- `internal/plugins/static` - register `static` protocol provider (`| skipped`, named tables), emit unified `routes` envelope with `attributes`, delete `show static`
- `internal/plugins/connected` - register `connected` protocol provider with hidden RPC emitting unified `routes` envelope
- `internal/plugins/flowspec-firewall` - convert table command reference
- `internal/plugins/help` - rewrite AI help lines to `show rib`
- `internal/plugins/fib/kernel` - update backup report hint to `show rib ospf | fast-reroute`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Delete command YANG for retired paths; add `show rib rpf`, `show rib nexthop`, and each protocol provider's hidden RPC YANG in its own module |
| YANG validation constraints | N-A | No config leaf changes (unless Choice C-1(a) adds authz commit check) |
| YANG custom validators | N-A | No config leaf changes |
| CLI commands/flags | Yes | Consolidated `show rib` tree; no `--flag` |
| CLI grammar (keyword before value) | Yes | Verified by `./le cli grammar` |
| Editor autocomplete | Yes | Protocol-scoped keys, canonical families, protocol names, and sugar views complete from registries |
| Functional test for new RPC/API | Yes | TDD Functional Tests |
| Pipe completeness | Yes | Every answer passes through the unified `routes` envelope and pipe chain |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | No new runtime dependency |
| Doctor code per problem class | N-A | Policy and FIB doctor fix texts updated; refusals are operator command errors |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | Feature page of the RIB commands, found via `./le feature report` at implementation |
| 2 | Config syntax changed? | No | No config change |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `website/data/command-equivalents.json` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (the departed Design decisions rows above, Command Categories, RIB Commands) |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/cli.md`, `docs/guide/route-policy.md`, OSPF/IS-IS/static guides |
| 7 | Wire format changed? | No | No protocol wire changes |
| 8 | Plugin SDK/protocol changed? | Yes | `ai/rules/plugins.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/commands.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/cli/output-and-pipes.md`, `docs/architecture/cli/command-completion.md`, `docs/architecture/api/birdwatcher-compat.md`, `docs/architecture/rib/unified-locrib.md` |
| 13 | Route metadata keys added/changed? | Yes | `docs/architecture/rib/unified-locrib.md` and `docs/architecture/api/commands.md` (unified `routes` envelope, flat core fields, nested `attributes`, aligned `KernelRoute` keys) |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/plugin-overview.md`, `docs/features/plugins.md`, `docs/guide/status.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec plan/post-release/features/spec-show-rib-every-protocol.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Convert all examples of retired spellings by script |

## Design presentation

### What changes

`show rib` becomes Ze's single control-plane routing-table command, retiring `show bgp rib`, `show bgp rib rpf`, `show rib candidates`, `show nexthop-table`, `show ecmp-groups`, `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route`, `show isis route`, and `show static`.

- **Default selector (`SelectByFirstAccepting`):** `show rib <word>` dispatches cleanly by type: IP address -> `| limit longest-match <ip>`, CIDR prefix -> `| limit exact <cidr>`, IP fragment (`10.0.`, `2001:db8:`) -> `| limit prefix <frag>`, registered protocol name (`bgp`, `ospf`, `isis`, `static`, `connected`, `bmp`, ...) -> `| limit protocol <name>`.
- **`show rib bgp` == `show rib | limit protocol bgp`:** because protocol selection is a `| limit` (pre-processing), every `| limit` precedes every view (`show rib bgp | limit peer edge1 | advertised`, `show rib bgp | limit family ipv4/unicast | status`), obeying the 2026-12-12 pre-vs-post rule without exception.
- **Modular protocol providers:** each protocol plugin registers its own extra `| limit` keys, value kinds, sugar views, supported canonical families, and hidden RPC on `show rib` (in-tree or Stage 1 external). Core code hardcodes zero protocol names.
- **Ergonomic sugar views stay:** `| best`, `| hidden`, `| ecmp`, `| received`, `| advertised`, `| sent-received`, `| fast-reroute`, `| skipped`, `| adj-rib-in`, `| pre-policy`, `| reason`, `| status`, `| summary`, `| count`, `| totals`, `| histogram`.
- **Unified data structure:** every row view returns `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}` with flat one-row-per-path rows, shared core top-level fields (`prefix`, `family`, `protocol`, `selected`, `next-hop`, `interface`, `distance`, `metric`, `age`, `table`, `route-type`, `hidden`, `hidden-reason`, `ecmp-paths`), and protocol-specific fields nested under `attributes` with nested pipe lookup.
- **Loc-RIB children and dataplane boundary:** `show rib rpf` (moved from `bgp-rib` to `sysrib`) and `show rib nexthop` live as isolated children of `show rib`; `show route` (OS kernel, with `KernelRoute` JSON keys aligned to `prefix`/`next-hop`/`interface`) and `show fib *` (dataplane) stay separate.

### Before and after

| Operator intent | Before | After |
|-----------------|--------|-------|
| All Loc-RIB candidates across protocols | `show rib candidates` (nested `paths[]`) | `show rib` (flat one-row-per-path in `routes` envelope) |
| Selected Loc-RIB winners only | `show rib` (bare array) | `show rib \| best` (or `show rib best`) |
| Longest-match lookup across Loc-RIB | `show rib candidates` (no LPM) | `show rib 10.1.1.1` (`show rib \| limit longest-match 10.1.1.1`) |
| BGP received routes from peer `edge1` | `show bgp rib \| limit peer edge1` | `show rib bgp \| limit peer edge1` (`show rib \| limit protocol bgp \| limit peer edge1`) |
| BGP advertised routes to `edge1` | `show bgp rib \| limit peer edge1 \| advertised` | `show rib bgp \| limit peer edge1 \| advertised` |
| BGP best paths | `show bgp rib \| best` (`"best-path"` key) | `show rib bgp \| best` (`"routes"` key) |
| BGP status for IPv4 unicast | `show bgp rib \| limit family ipv4/unicast \| status` | `show rib bgp \| limit family ipv4/unicast \| status` |
| OSPFv3 routes / TI-LFA backups | `show ospf ipv6 route` / `show ospf route fast-reroute` | `show rib ospf \| limit family ipv6/unicast` / `show rib ospf \| fast-reroute` |
| IS-IS IPv6 routes | `show isis route \| limit family ipv6` | `show rib isis \| limit family ipv6/unicast` |
| Static skipped routes / connected prefixes | `show static` / (none) | `show rib static \| skipped` / `show rib connected` |
| Loc-RIB RPF lookup / next-hops / ECMP | `show bgp rib rpf ...` / `show nexthop-table` / `show ecmp-groups` | `show rib rpf ...` / `show rib nexthop` / `show rib \| ecmp` |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| `show rib \| bgp` (protocol as first pipe view, 2026-12-11 draft) | Conflicts with the 2026-12-12 ruling that `\| limit` is always pre-processing before views (`show rib \| bgp \| limit peer edge1` puts `\| limit` after a view) and splits `show rib \| bgp` from `show rib \| limit protocol bgp` into two different answers |
| `show rib bgp` as a child command path | Breaks pipe-wins (`docs/architecture/api/commands.md`, 2026-08-21) and duplicates pipe registration across per-protocol paths; `SelectByFirstAccepting` gives the same ergonomics as pure sugar for `show rib \| limit protocol bgp` |
| Keep `show bgp rib` and `show <protocol> route` beside `show rib` | Violates `ai/rules/no-layering.md` (two spellings of one answer) |
| Merge `show route` (OS kernel) and `show fib` (dataplane) into `show rib` | Control-plane RIB, OS kernel table, and programmed dataplane FIB are distinct operational layers; keeping them separate while aligning `KernelRoute` JSON keys avoids conflating control and forwarding planes |
| Drop sugar views (`\| best`, `\| advertised`, `\| fast-reroute`) in favor of `\| where` only | Hurts daily operator ergonomics; Thomas confirmed on 2026-12-13 that ergonomic sugar words stay alongside `\| limit` and `\| where` |

### Documents departed from

- `docs/architecture/api/commands.md`, Design decisions, 2026-11-30 ("A pipe operation works on the answer of the command before it"): `\| limit protocol <p>` on a provider-enabled command (`show rib`) dispatches to `<p>`'s registered protocol provider (another plugin's table holding non-Loc-RIB paths) while preserving the unified `routes` envelope and core fields.
- Same page, 2026-11-24 ("Uniform route payload shape and pipe lookup"): rule holds and extends to all `show rib` protocols and `\| best`; examples reworded from `show bgp rib` to `show rib` / `show rib bgp`.
- Same page, 2026-12-10 (per-command `\| limit` key types): rule holds; `show bgp rib` and `show isis route` retire into `show rib`, where `\| limit family` uses canonical registered Ze families across all protocols (narrowed per provider).
- Same page, 2026-12-10 (`\| limit family` on `show bgp` and `show bgp rib`): rule holds; `show bgp rib` and `show isis route` retire into `show rib` with canonical families and Tab completion.
- Same page, 2026-12-10 (retired spellings filling a typed word): rule holds; `protocol` of `show bgp rib` becomes `protocol` of `show rib`.
- Same page, 2026-12-11 (warning for a configured object named like a child word): widens derivation to include retired-spelling words from the same registry so a BGP peer named `rib` keeps its warning.
- Same page, 2026-12-12 (IP-only one word after `show bgp rib`): moves to `show rib` and extends `SelectByFirstAccepting` with registered protocol names (`protocol`) as the 4th choice after `longest-match`, `exact`, and `prefix` (approved by Thomas on 2026-12-13).
- Same page, 2026-12-12 (`\| limit` pre-processing vs `\| where` post-processing): rule holds unchanged; examples reworded from `show bgp rib` to `show rib bgp`.
- `docs/architecture/cli/command-completion.md`, Design decisions, 2026-12-10: rule holds unchanged; example reworded from `show bgp rib` to `show rib` / `show rib bgp`.

### Choices for Thomas

The main session asks these two remaining minor choices (core structure, `SelectByFirstAccepting`, sugar views, retirements, `show rib rpf`/`nexthop`, unified schema, and `show route`/`show fib` separation were settled on 2026-12-13):

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | What an authorization profile entry naming a retired command path does (for example `deny show bgp rib` written before this work; after it, the canonical command is `show rib \| limit protocol bgp`) | (a) recommended: refuse such an entry at config commit naming the exact replacement (`show rib \| limit protocol bgp`), derived from the command registry's retired spellings, so a deny rule can never silently fail open. (The `authz` component joins Subsystems changed before implementation.) (b) accept the entry at commit and report a `ze doctor` warning naming the replacement | (a) — Thomas (2026-12-13): "no backward compatibility rule" (refuse at commit; never accept retired paths) |
| C-2 | Whether `\| sent` stays as a synonym beside `\| advertised` on `show rib bgp` | (a) recommended: retire `\| sent` with a refusal pointing to `\| advertised`, keeping one canonical sugar word per concept (matching `\| best` for winners). (b) keep `\| sent` as an accepted synonym for `\| advertised` | (a) — Thomas (2026-12-13): "no backward compatibility rule" (retire `\| sent`, keep `\| advertised` only) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- protocol provider registry (`internal/component/command`), Stage 1 `ProtocolProviders` declaration (`pkg/plugin/rpc`, `pkg/plugin/sdk`, `internal/component/plugin/server`), `SelectByFirstAccepting(longest-match, exact, prefix, protocol)` on `show rib`, `partitionPipeChain` protocol-scoped key/view merging, canonical-line authorization, hidden-RPC direct-call refusal, and `bgp` provider wired over `bgp-rib` with `show bgp rib` deleted
   - Tests: `TestShowRibSelectByFirstAccepting`, `TestProtocolProviderPipelinePartition`, `TestProtocolProviderRegistrationRefusals`, `TestStage1ProtocolProviderDeclared`, `TestProviderHiddenRPCRefusedWhenTyped`, `TestProtocolProviderAuthorizedOnCanonicalLine`, `show-rib-bgp-provider`
   - Verify: entry point is reachable, BGP provider answers under `show rib bgp`, and `show bgp rib` is refused with exact fix
2. **Phase: sysrib unified schema, shared views, and children** -- move `route-protocol` / IP / canonical `route-family` value kinds to `sysrib`, flatten bare `show rib` to `{"routes": [...]}` one-row-per-path, implement shared `| limit` keys (`longest-match`, `exact`, `covering`, `longer`, `prefix`, `protocol`, `family`, `next-hop`, `table`) and views (`best`, `hidden`, `ecmp`, `status`, `summary`, `count`, `totals`, `histogram`), move `show rib rpf` to `sysrib`, add `show rib nexthop`, retire `show rib candidates`, `show nexthop-table`, `show ecmp-groups`
   - Tests: `TestShowRibUnifiedEnvelopeAndFlatRows`, `TestShowRibWithoutBGPBuild`, `show-rib-every-path`, `show-rib-shared-views`, `show-rib-children`
3. **Phase: Protocol providers (OSPF, IS-IS, static, connected, BMP) and `show route` key alignment** -- implement `ospf`, `isis`, `static`, `connected`, and `bmp` providers emitting unified `routes` envelope with canonical families and nested `attributes`, unify BGP `| best` envelope (`routes` instead of `best-path`), align `KernelRoute` JSON keys (`prefix`, `next-hop`, `interface`), retire `show ospf route*`, `show ospf ipv6 route`, `show isis route`, `show static`
   - Tests: `TestShowRouteKernelRouteKeys`, `show-rib-ospf-provider`, `show-rib-isis-provider`, `show-rib-static-connected`, `show-rib-bgp-provider-forked`
4. **Phase: Refusals, completion, and hiding-word warning** -- completer integration for protocol-scoped keys/families/views, retired spellings with carried stages across all parents, hiding-word warning over retired spellings (`bgp-peer-named-rib-warned`), authz retired-path check per Choice C-1
   - Tests: `TestProtocolProviderCompletion`, `TestRetiredRoutingTableSpellings`, `TestObjectNamedLikeRetiredWordWarned`, `TestAuthzEntryNamingRetiredSpelling`, `show-rib-retired-spellings`, `bgp-peer-named-rib-warned`
5. **Phase: Convert every user and update docs** -- scripted migration of internal senders (`lg`, `api/rest`, `bmp`, `cmd/peer`, `flowspec-firewall`, `chaos`, `policy/doctor`, `fib/kernel`, `help`, `mcp`, `netlab`), tests, interoplab checkers, fixtures, terminal demos, and all documentation listed in the Documentation Update Checklist
   - Verify: `./le cli dispatch check`, `./le cli catalog check`, `./le cli grammar`, and all converted suites

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-20 has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | Every provider returns the unified `routes` envelope, flat one-row-per-path rows, canonical families, top-level core fields, and nested `attributes`; `show rib <proto>` and `show rib \| limit protocol <proto>` return identical JSON |
| Naming | Provider names are the canonical `redistevents` names; one canonical sugar word per concept |
| Data flow | `sysrib` and `command` hardcode zero protocol names; protocol dispatch happens in `Dispatcher`, never in a protocol handler |
| Operator errors and doctor codes | Every refusal has a problem, a why, and the exact fix (`ai/rules/user-facing-errors.md`) |
| Rule: no-layering | No retired spelling executes; no hidden provider RPC executes for a direct operator call |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Zero operator paths for `show bgp rib`, `show bgp rib rpf`, `show rib candidates`, `show nexthop-table`, `show ecmp-groups`, `show ospf route`, `show ospf route fast-reroute`, `show ospf ipv6 route`, `show isis route`, `show static` | `./le cli catalog check` and `TestRetiredRoutingTableSpellings` |
| Zero senders of retired spellings across code, tests, demos, and docs | `./le cli dispatch check` and `git grep` over the retired paths |
| Unified `routes` envelope across every `show rib` row view (zero bare route arrays, zero `best-path` key) | Unit and `.ci` JSON assertions across all providers and views |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | `show rib <proto>` and `show rib \| limit protocol <proto>` authorize on one canonical pipe string (AC-18); direct operator calls to hidden provider RPCs are refused (AC-11); retired paths in authz profiles never fail open (AC-19, C-1) |
| Input validation | Every shared and protocol-scoped `\| limit` key validates its value via its declared value kind before dispatch; invalid Stage 1 provider declarations are rejected with bounded name lengths |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood -> RESEARCH |
| Lint failure | Fix inline. If architectural -> DESIGN |
| Functional test fails | Check the AC: wrong AC -> DESIGN, correct AC -> IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Making protocol selection `| limit protocol <p>` with `show rib <p>` as its `SelectByFirstAccepting` shortcut resolves the tension between the 2026-12-11 `show rib | bgp` idea and the 2026-12-12 ruling that `| limit` always precedes views: `show rib bgp | limit peer edge1 | advertised` is purely pre-processing `| limit` stages followed by views, and eliminates the confusing split where `show rib | bgp` and `show rib | limit protocol bgp` previously meant two different tables.
- Moving `show bgp rib rpf` to `show rib rpf` in `sysrib` matches what the code already does (`loc.LPM` on the system Loc-RIB) and removes the last child under `show bgp rib`.
- A flat one-row-per-path `routes` envelope with shared top-level core fields and nested `attributes` makes generic pipes (`| where`, `| sort`, `| select`, `| count`, `| resolve`, `| origin`) uniform across Loc-RIB and every protocol provider without sacrificing protocol-specific richness.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| `show rib` uses `SelectByFirstAccepting(longest-match, exact, prefix, protocol)` so `show rib bgp` == `show rib \| limit protocol bgp` | `show rib \| bgp` view; `show rib bgp` child path | Obeys the 2026-12-12 `\| limit`-before-views ruling, eliminates split meaning between `show rib bgp` and `show rib \| limit protocol bgp`, and keeps IP lookup first-class |
| Separate `ProtocolProvider` registry keyed by `(command, protocol)` with Stage 1 support | Letting protocol plugins mutate `show rib`'s single operation set; hardcoding protocols in `sysrib` | Preserves one owner per operation set, works across forked processes and third-party plugins, and keeps zero protocol names in core packages |
| Unified `{"routes": [...], "routes-total": ..., "prefixes-total": ..., "routes-selected": ...}` flat one-row-per-path envelope with nested `attributes` | Keeping bare arrays, nested `paths[]`, and `best-path` | Makes `\| where`, `\| sort`, `\| select`, `\| count`, and `\| json` uniform across every protocol and view |
| Keep ergonomic sugar views (`\| best`, `\| hidden`, `\| ecmp`, `\| received`, `\| advertised`, `\| fast-reroute`, `\| skipped`, ...) | Requiring `\| where` for everything | Preserves daily operator speed while staying composable with `\| limit` and generic pipes |
| Move RPF and next-hop table to `show rib rpf` and `show rib nexthop` in `sysrib`; keep `show route` and `show fib *` separate (aligning `KernelRoute` JSON keys) | Keeping `show bgp rib rpf` / `show nexthop-table` or merging kernel/FIB into `show rib` | Cleanly separates control-plane RIB from OS kernel and dataplane FIB while removing `ze_bgp` coupling from RPF |

## Known Limitations
- Bare `show rib` shows only the best CIDR path BGP offered Loc-RIB (not BGP's non-best or non-CIDR paths); full BGP/VPN/EVPN/FlowSpec inspection uses `show rib bgp`.
- Two minor open choices (C-1 and C-2) remain for Thomas's selection before implementation.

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
- [ ] AC-1..AC-20 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/command/`, `./le test unit pkg path ./internal/component/sysrib/`, `./le test unit pkg path ./internal/component/plugin/server/`, `./le test unit pkg path ./internal/component/bgp/plugins/cmd/rib/`, `./le test unit pkg path ./internal/component/iface/`, `./le test functional plugin`, `./le test functional ui`, `./le test ospf`, `./le test isis`, `./le test static`, `./le cli dispatch check`, `./le cli catalog check`, `./le cli grammar`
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
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-show-rib-every-protocol.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
