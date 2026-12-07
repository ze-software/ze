# Spec: show bgp rib best and show bgp rib describe one route differently

| Field | Value |
|-------|-------|
| Status | design |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Best-route output must expose attributes to the operators that already consume ordinary route rows. |
| Scope | cli |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Topic | Decision |
|-------|----------|
| Uniform route payload shape and pipe lookup | Nest `show bgp rib` path attributes under `attributes` to match `show bgp rib best` uniformly (separating route metadata from BGP path attributes on both commands), and teach pipe operators (`display`, `where`, `resolve`, `origin`) nested attribute lookup. |

## Task

**The problem.** Two commands describe one route, and they put the same facts
in different places. `show bgp rib` writes every path attribute flat into the
row, beside `peer` and `prefix`. `show bgp rib best` writes four fields at the
top level and puts the path attributes one level down, under `attributes`. An
operator chain that reads the next hop of one answer does not read it in the
other.

**What the operator meets today on `show bgp rib best`.** `selectRecord`
(`internal/component/command/pipe_columns.go`) keeps the record that holds the
most requested fields, and refuses an equal match. The three outcomes below are
derived from reading that function against the best row, and were not run:

| Chain after `show bgp rib best` | Answer |
|---------------------------------|--------|
| `display prefix next-hop` | refused: one field is in the row and one in `attributes`, an equal match. The refusal names `display attributes next-hop prefix` as the fix |
| `display family prefix next-hop` | rows holding `family` and `prefix` and no next hop: the row wins two fields to one, and the next hop is cut with no message |
| `display next-hop origin` | rows holding `attributes` alone, with no prefix to say which route each one is |

The same three chains after `show bgp rib` answer every field asked for.

**The decision.** Thomas decided on 2026-11-24 (table above) that both
commands nest the path attributes under `attributes`, so that a row separates
what describes the route in the RIB (its peer, direction, prefix, best mark,
age, stale mark) from the BGP path attributes it carries, and that the pipe
operators find a field inside `attributes`.

**The work.**

1. `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` write the
   path attributes under `attributes`, as `show bgp rib best` does. Both row
   kinds hold the same attribute keys in the same place.
2. `stale` and `stale-level` describe the route in the RIB, so they sit at the
   top level of both row kinds. Today a best row carries them inside
   `attributes`.
3. A command declares that a key of its row holds a nested record of that row.
   `display` then selects a field of the nested record as a field of the row,
   and `| table` and `| text` print the nested record's fields as columns of
   the row. The four route commands declare `attributes`.
4. Every reader of the route rows the repository carries follows: the looking
   glass, the interop checkers, the fixtures, the `.ci` scenarios and the
   documentation pages.

Ze is unreleased, so the flat keys are moved outright and no second spelling
is kept (`ai/rules/cli.md`).

The operator named `where` in the decision does not exist: `pipeCatalog`
(`internal/component/command/pipe_catalog.go`) holds no operator of that name.
This spec adds none. It is listed under `### Choices for Thomas`.

## Required Reading

- [ ] `ai/doors/system.md` - who outside the repository reads a command answer
  → Constraint: an API client and a script that reads `| json` hold the key places as a contract; the move is made on purpose, with its pages, in one piece of work
  → Constraint: a new declaration is a registration the owning command makes; the command model names no BGP word
- [ ] `ai/doors/commands-cli.md` - the command model is infrastructure
  → Constraint: `internal/component/command` holds no knowledge of any one owner, so the word `attributes` is declared by the RIB command package and never written in the pipe layer
  → Constraint: a script that reads `| json` breaks when a key moves, so every reader the tree carries is converted in the same work
- [ ] `ai/doors/bgp-plugins.md` - the RIB plugin can run in another process
  → Constraint: the row is the only thing that crosses to the pipe layer; the declaration is made by the builtin RIB command package, which the daemon links, and needs no call into the plugin
- [ ] `ai/doors/api-surfaces.md` - the looking glass is a thin adapter with an outside contract
  → Constraint: the birdwatcher and RFC 8522 answers keep every key; only the place the looking glass reads the attributes from changes
- [ ] `docs/architecture/api/commands.md` - "`| display` and `| fill`: the operator's own answer" and "Per-command declarations: what a command says about itself"
  → Decision: without a named container, the record holding the most requested fields wins and an equal match is refused
  → Constraint: selection is applied to the data before formatting, so JSON and text keep the same fields; the structured formats keep the answer's shape
- [ ] `ai/rules/cli.md` - one concept carries one name
  → Constraint: JSON keys are kebab-case, and a retired spelling is replaced outright with no alias

**Key insights:** (minimal context to resume after compaction)
- `enrichRouteMapFromEntry` and `enrichRouteMapFromRoute` write into whatever map they are given; the best row gives them a separate map and the route row gives them the row itself. That one difference is the defect.
- `resolveJSON` already walks into nested maps, so `| resolve` and `| origin` need no change for a nested `next-hop`.
- The looking glass already lifts the best row's `attributes` to the top of the row (`normalizeBestPathRows`); after this work both row kinds take that one lift.
- `| table` prints a nested object as a sub-table inside one cell today. Without the nested-record declaration, nesting would cost `show bgp rib | table` its next-hop and AS-path columns.

## Current Behavior

**Source files read:**
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline_best.go` - `bestResult` carries the JSON keys `family`, `prefix`, `best-peer`, `multipath-peers` and `attributes`; `bestResultFor` hands `enrichRouteMapFromEntry` a separate map and stores it under `attributes`; `bestRowJSON` and `bestRowWriter.record` both encode that value
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline.go` - `serializeRouteItem` seeds a row with `family` and `prefix` and calls `enrichRouteMapFromEntry` (received route) or `enrichRouteMapFromRoute` (sent route) against that same row; for a sent route it writes `next-hop` itself; `showRow` adds `peer`, `direction` and the three `origin-*` keys of a local route
- [ ] `internal/component/bgp/plugins/rib/rib_attr_format.go` - `enrichRouteMapFromEntry` writes `stale` and `stale-level`, then `next-hop` as a plain string, then `origin`, `as-path`, `med`, `local-preference`, `community`, `large-community` and `extended-community`, each as an object holding `value` and the three flag booleans; `enrichRouteMapFromRoute` writes the same seven attribute objects for a sent route
- [ ] `internal/component/command/pipe_columns.go` - `selectRecord` counts the requested fields a record holds, then searches every unrequested key for a nested record: a nested record with more matches replaces the row, one with as many is refused through `displayAmbiguousError`, and a requested key that holds a container chooses its record explicitly
- [ ] `internal/component/command/pipe_table.go` - `renderList` makes one column per top-level key of the rows; `cellFromField` shows a declared child of an object-valued field (`RegisterTableColumnValues`); `cellFromValue` renders any other object as a sub-table inside the cell
- [ ] `internal/component/command/column_order.go` - `RegisterColumns`, `RegisterTableColumnValues` and `RegisterTableColumnLabels` each keep one declaration per command path in a `newDeclarationRegistry`
- [ ] `internal/component/command/pipe_resolve.go` - `resolveJSON` walks every nested map and list, and adds `<key>-name` beside a declared address field wherever it finds one
- [ ] `internal/component/command/pipe_catalog.go` - `pipeCatalog` holds the generic operators; none is named `where`
- [ ] `internal/component/bgp/plugins/cmd/rib/rib.go` - `registerPipeFilters` declares the eleven columns of `show bgp rib`, the `value` child of seven attribute columns for four route commands, and `peer` and `next-hop` as address fields; `registerRibAnswerShapes` declares the same for `show bgp peer rib`, and for `show bgp rib best` the columns `family`, `prefix`, `best-peer`, `multipath-peers`, `attributes` and the address fields `best-peer` and `next-hop`
- [ ] `internal/component/lg/handler_ui.go` - `extractRoutes` passes `routes` rows to `normalizeRouteRows` and `best-path` rows to `normalizeBestPathRows`; the second lifts every key of `attributes` to the top of the row, and both unwrap the attribute objects
- [ ] `internal/component/lg/handler_api.go` - `transformRoutes` reads `next-hop`, `med`, `origin`, `as-path`, `local-preference` and the three community keys from the top of the rows `extractRoutes` answers
- [ ] `internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go` - `prePolicyViewPath.row` writes a third row kind: `next-hop` at the top, every wire attribute under `attributes`, and five of them copied to the top as well

**Behavior to preserve:**
- Every answer keeps its envelope key (`routes`, `best-path`), its row count and its row order.
- Each attribute keeps its key and its value: `next-hop` a plain string, the seven others an object holding `value`, `optional`, `transitive` and `partial`.
- `peer`, `direction`, `family`, `prefix`, `path-id`, `add-path`, `raw-nlri`, `best`, `age`, the resolvability keys, `ineligible-reason` and the three `origin-*` keys stay at the top of a route row. `family`, `prefix`, `best-peer` and `multipath-peers` stay at the top of a best row.
- The RIB's own pipe operations (`limit`, `prefix`, `path`, `community`, `family`, `match`, `count`, `histogram`, `graph`, `detail`, `totals`) keep selecting the same routes: they read the route and the row's bytes, never a key's depth.
- `| resolve` and `| origin` keep decorating `peer`, `best-peer` and `next-hop`.
- `display` over a command that declares no nested record selects and refuses exactly as it does today.
- The rendered table of `show bgp rib` keeps its eleven columns in their order.
- The birdwatcher and RFC 8522 answers the looking glass serves keep every key and value.
- The pre-policy received view of `bgp-adj-rib-in` is not touched.

**Behavior to change:**
- A route row carries its path attributes under `attributes`.
- A best row carries `stale` and `stale-level` at its top level.
- `display` over the four route commands answers every requested field, whether the row or its `attributes` holds it.
- `show bgp rib best | table` prints one column for each attribute.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Attribute writers | `internal/component/bgp/plugins/rib/rib_attr_format.go` `enrichRouteMapFromEntry`, `enrichRouteMapFromRoute` | Write the attributes into the map they are given | extends: every caller gives them the `attributes` map; the stale marks leave `enrichRouteMapFromEntry` for the row writers |
| Best row | `rib_pipeline_best.go` `bestResult`, `bestResultFor` | Nests the attributes | extends: gains the two stale keys at the top; its nesting is the shape both rows take |
| Route row | `rib_pipeline.go` `serializeRouteItem`, `showRow` | Writes the attributes flat | replaces: the flat write is removed and the attributes are nested, with no second copy at the top |
| Per-command declarations | `internal/component/command/column_order.go` `newDeclarationRegistry`, `RegisterColumns`, `RegisterTableColumnValues`; `docs/architecture/api/commands.md`, "Per-command declarations" | Hold what a command says about its answer, by command path | extends: one more declaration in the same registry kind, the nested-record declaration. No new registry mechanism |
| Table column values | `RegisterTableColumnValues`, read by `tableStyle.cellFromField` | Shows the `value` child of an attribute object in a cell | extends: applies unchanged to a column that comes from the nested record |
| Display selection | `pipe_columns.go` `selectRecord` | Chooses one record by the most requested fields, refuses an equal match | extends: a declared nested record is part of the row and is selected with it. Every other nested value keeps today's rule |
| Table rows | `pipe_table.go` `tableStyle.renderList`, `renderRecordWithHeadings` | One column per top-level key | extends: the fields of a declared nested record are columns of the row |
| Address decoration | `pipe_resolve.go` `resolveJSON`, `pipe_origin.go` | Walk nested maps and decorate declared address fields | does not apply: they reach a nested `next-hop` today and need no change; an acceptance criterion holds it |
| Explicit container in a display | `selectRecord`, the `explicit` branch | `display attributes next-hop` keeps the named container narrowed | does not apply as the fix: it makes the operator type a different chain for each row depth, which is what the decision removes. It keeps working |
| Command-owned pipe operation | `pipe_catalog.go`, the `override` of `display` | Lets a command replace a row operator with its own | does not apply: the output formats cannot be replaced by a command, so a RIB-owned `display` would still leave `\| table` with one `attributes` cell |
| Looking-glass row normalizer | `internal/component/lg/handler_ui.go` `normalizeBestPathRows` | Lifts `attributes` to the top of a best row | extends: `normalizeRouteRows` takes the same lift, through one shared step |
| Stage 1 answer-shape declaration | `rpc.CommandDecl` (`Shape`, `Columns`, `AddressFields`) | Lets an external plugin declare its answer | does not apply: the route commands are declared by the builtin RIB command package, and `RegisterTableColumnValues` and the labels are registry-only in the same way. No `pkg/` field is added until a plugin needs one |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "The command registry and its declared answer shapes, the YANG schema, the JSON format" | agrees | The move is deliberate, every reader the repository carries is converted in the same work, and the pages that show the rows change with it |
| `ai/doors/commands-cli.md` | Where it sits | the door covering `internal/component/command` | "it must hold no knowledge of any one owner" | agrees | The pipe layer gains a declaration kind and reads it; the word `attributes` is written only by the RIB command package |
| `ai/doors/api-surfaces.md` | Who depends on it from outside | the door covering `internal/component/lg` | "which is normative: endpoints, envelope, snake_case keys" | agrees | The looking glass changes only where it reads the attributes; the answers it writes keep every key |
| `ai/doors/bgp-plugins.md` | Where it sits | the door covering `internal/component/bgp/plugins` | "Every one can run in another process." | agrees | The row bytes are the whole contract between the RIB plugin and the pipe layer, and the declaration is made in the daemon by the builtin command package |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path, selector or pipe operation is added or renamed; the change is inside the rows and in how two existing operations read them |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer" | agrees | `display` stays the one generic implementation and still works on any answer; it reads a declaration of the command, as `resolve` reads the address fields, and no command replaces it |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Restart, reboot and restore are not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | A single route row still renders as key-value rows, with the nested record's fields among them; no sibling list moves, and `\| json`, `\| yaml`, `\| ndjson` and `\| raw` write the nested row as the command answered it |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "never subcommands under `show bgp peer`" | agrees | No subcommand is added; `show bgp peer rib` keeps its path and its declarations |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | No interface command is added |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | What the RIB sends to a peer is not touched; the rows of a show answer keep the order the walk gives them |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "It loads the connected routes source itself" | agrees | Next-hop resolution is not touched; the resolvability keys of a row keep their place at the top |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No commit verdict is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "by one verdict that is the same at each" | agrees | No start, commit, reload or validate verdict is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | The firewall is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No backend selector is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | The row shows the next hop a route carries and rewrites none |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "exposed in two authoring forms" | agrees | No policy syntax is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain step is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | No next-hop folding is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | The row keeps showing an IPv4 or an MP_REACH next hop under the one key `next-hop` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No forwarding behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | The implied display is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start path is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start" | agrees | No start path is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "hold for the additional services only" | agrees | No boot ordering is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | No boot failure handling is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor publishes a read-only peer list" | agrees | The reactor and its subscriber path are not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "is reported for the affected peers" | agrees | Peer failure reporting is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No commit or session behavior is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The firewall schema is not touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | MPLS is not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | Listeners are not touched |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "can commit the first or a later version of a declared device" | agrees | Fleet editing is not touched; the hidden fleet source of the RIB answers its own document and no route row |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | No engine operation is added; the answer protocol and the Stage 1 declaration keep their formats |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "never drops events on queue overflow" | agrees | Event delivery is not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "is dropped when it fails, and ze starts without it" | agrees | Plugin start is not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | No grant is touched |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "use symmetric `short-lived` and `long-lived` containers" | agrees | Graceful restart config is not touched; the stale mark it produces keeps its two keys and moves only on the best row |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | The config printer is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | The config printer is not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "is not shown in the view under that context's path" | agrees | Validation hints are not touched |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list" | agrees | Config list keys are not touched |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | UPDATE building is not touched |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "is a same-session write that carries the stored sent receipt and no replay marker" | agrees | Replay and the sent record are not touched; a sent row is read, never written |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | Offline validation is not touched; the new declaration is a pure value made at registration |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | Refusal accounting is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | The implied display is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | No bus registration changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | No send list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "limits who may address a participant" | agrees | No receive list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No allow-list is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No bus filter is touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | That display is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "is controlled on the bus only, never on a BGP peer" | agrees | Route distribution is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG changes, so the precompiled schema is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | Key handling is not touched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "BGP family selection uses `show bgp family <afi> <safi>`" | agrees | No token position changes; the RIB's `family` operation stays a pipe operation |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "are `bgp epe` and `bgp ls-export`" | agrees | No configuration path is touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | Route refresh is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection" | agrees | The bridge builds its own answers and reads no route row of `show bgp rib` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | The wrapper is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | Migration is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "over pooled `WriteBatchFrame` `MuxConn` batching" | agrees | Event transport is not touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | The converted checkers declare no new kernel capability |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | That comparison reads wire frames and no route row |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | The VPN helper is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Looking-glass authentication is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | Login is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | The API gate is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "against the underlying show commands Looking Glass dispatches" | agrees | The looking glass dispatches the same commands under the same identity; only the place it reads the attributes in the answer changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after login" | agrees | Login redirects are not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "are both named `secret` on every surface with an `auth-mode` leaf" | agrees | No auth leaf is touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | Transport is not touched |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Transport is not touched; the RFC 8522 answer keeps its keys |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "the entry in the bin directory is a launcher script, never a symbolic link" | agrees | Installation is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | The launcher is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher" | agrees | The unit is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other" | agrees | Version removal is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | No command spelling changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh" | agrees | No installer is added |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run" | agrees | Privileges are not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | Release layout is not touched |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "emits the root-privileged kernel-module loading pre-step" | agrees | The service unit is not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "one looking glass serves HTTP and HTTPS at the same time" | agrees | Listeners are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "use the shared `listenerTLSMaterial` precedence" | agrees | Certificates are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting" | agrees | Certificates are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "Serving the API, in `secret` or `user` mode, on a non-loopback listener without TLS" | agrees | Transport is not touched |

## Data Flow

### Entry Point
- An operator, a script or an API client runs `show bgp rib`, `show bgp peer rib`, `show bgp rib protocol` or `show bgp rib best`, with or without a pipe chain. The looking glass runs the same commands through the dispatcher.

### Transformation Path
1. The builtin RIB command package forwards the command to the `bgp-rib` plugin with the pipe operations the command declares.
2. The plugin walks the routes, applies its own operations to each route, and writes one row for each route that remains: `showRow` for a route row, `bestResultFor` for a best row. Each row holds the route's own facts at the top and its path attributes under `attributes`.
3. The rows cross to the daemon as records of the answer protocol.
4. The pipe layer runs the rest of the chain. `display` reads the nested-record declaration of the command and selects a requested field from the row or from its nested record. `resolve` and `origin` decorate the declared address fields at any depth.
5. A structured format (`| json`, `| yaml`, `| ndjson`, `| raw`) writes the rows as they are. `| table` and `| text` read the same declaration and print the nested record's fields as columns of the row.
6. The looking glass lifts `attributes` to the top of each row it received, then builds its pages and its birdwatcher answer from the lifted row.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| RIB plugin to pipe layer | record rows over the answer protocol; the row's JSON is the contract | No |
| RIB command package to pipe layer | the nested-record declaration, by command path | No |
| Daemon to looking glass, REST, gRPC, MCP, SSH and web clients | the JSON answer | No |

### Changed-Wire Census

**Search evidence:** searched `internal`, `cmd`, `pkg`, `scripts`, `test` and `website/src` in Go, Python, shell, templ, JavaScript, `.ci`, `.et` and `.wb` files for the command strings `show bgp rib`, `bgp rib best`, `show bgp peer rib` and the envelope keys `routes` and `best-path`, and counted in each file the route attribute keys. Positive control: the search found `rib_pipeline_best.go`, the writer of `best-path`. Every call of `enrichRouteMapFromEntry`, `enrichRouteMapFromRoute`, `serializeRouteItem`, `showRow` and `bestResultFor` was listed. The list of files was cut at 150 lines, inside `test/plugin/`, so the `.ci` rows below name a directory and not a complete file list: the scoped functional runs find the rest. `internal/chaos/inprocess/state_checker.go` and `internal/le/test/integration/stress.go` send the command and name no attribute key. No Python or shell file outside a `.ci` scenario was found. Not searched: `website/` beyond `website/src`, and the documentation pages, which `./le spec citation anchors` lists.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|---------------------------------------|
| route-row keys of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` | writer | `rib_pipeline.go` `serializeRouteItem`, `showRow`, with `rib_attr_format.go` `enrichRouteMapFromEntry` and `enrichRouteMapFromRoute` | attributes written into the row map | migrates: attributes under `attributes`; `stale` and `stale-level` written at the top by the row writer |
| route-row keys of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` | writer | `rib_pipeline_detail.go`, the caller of `showRow` | builds its row from `showRow` | migrates with `showRow`; the keys it adds stay at the top |
| route-row keys of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` | reader | `cmd/rib/rib.go` `registerPipeFilters`, `registerRibAnswerShapes` | column orders, table column values, address fields | preserved: the names stay; gains the nested-record declaration for the four route commands |
| route-row keys of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` | reader | `internal/component/lg/handler_ui.go` `extractRoutes`, `normalizeRouteRows`, and through them `handler_api.go` `transformRoutes`, `handler_rfc8522.go`, `graph.go`, `graph_nexthop.go`, `graph_trace.go` | read the attributes at the top of the normalized row | migrates: `normalizeRouteRows` lifts `attributes`; the readers behind it are unchanged |
| route-row keys of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` | reader | `internal/le/interoplab/bgp`, the checkers that decode a route row (`check_fib_depth.go`, `check_llgr.go`, `check_rfc2545_neighbor_flip.go`, `check_gr_retention_bird_predicate.go`, `check_aigp_source_cost.go`, `check_policy_final.go`, `check_drain_predicate.go`, `check_export_policy_reload_predicate.go`, `check_rfc4271_partial_bit.go`) | struct fields tagged `next-hop`, `community`, `stale`, `stale-level` | migrates: each decoder that reads a `show bgp rib` row reads the attribute inside `attributes`; `stale` stays at the top. Each decoder is checked against the command it sends, because some of these read another command's answer |
| route-row keys of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` | reader | `internal/le/interoplab/bgp/check_extras.go`, the `contains` strings over `\| json compact` | match an attribute object as text | preserved: the attribute object keeps its bytes, and a text match does not read depth |
| route-row keys of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` | reader | fixtures under `internal/test/fixture` that read a route row (the `plugin_fixture_*`, `rfc4271_*`, `plugin_fixture_gr_retention*`, `plugin_fixture_llgr_*`, `rpki_selected_revalidation.go` files) and the `.ci` scenarios under `test/plugin` that run them | assert on attribute keys of a row | migrates: each assertion follows the key to `attributes`, with no assertion removed |
| route-row keys of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` | reader | a script or API client outside the repository that reads `\| json` | none in the tree | no migration: Ze is unreleased and the documentation pages state the row |
| best-row keys of `show bgp rib best` | writer | `rib_pipeline_best.go` `bestResultFor`, `bestResult` | `stale` and `stale-level` inside `attributes` | migrates: the two keys move to the top of the row; the attributes stay where they are |
| best-row keys of `show bgp rib best` | reader | `cmd/rib/rib.go` `registerRibAnswerShapes` | column order names `attributes` | migrates: the order names the attribute keys, and the command declares the nested record |
| best-row keys of `show bgp rib best` | reader | `internal/component/lg/handler_ui.go` `normalizeBestPathRows` | lifts `attributes` | preserved: the lift already exists and becomes the shared step |
| best-row keys of `show bgp rib best` | reader | `internal/test/fixture/register_show_rib_best_addpath.go`, `test/plugin/lg-best-table.ci` | read best rows | preserved for the attributes; an assertion on a stale mark follows it to the top |
| best-row keys of `show bgp rib best` | reader | a script or API client outside the repository | none in the tree | no migration: Ze is unreleased |

### Integration Points
- The declaration registry of `internal/component/command` - one more declaration kind, read by `display` and by the table and text renderers.
- `registerPipeFilters` and `registerRibAnswerShapes` - the four route commands declare `attributes`.
- `extractRoutes` of the looking glass - one lift for both row kinds.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The three answers of the Task table are what `show bgp rib best` gives today | derived from `selectRecord`; no daemon was run | the wiring `.ci` is written first and run against the unchanged tree: it must show the refusal and the cut | unvalidated |
| A-2 | A streamed answer and a bounded one reach the same display selection and the same table renderer | `RenderRecords` builds `tableStyleForCommand(command)` and runs `applyPipesRecords`; the positional record schema (`fields`) was not traced | `TestNestedRecordStreamedAndBounded` runs one row set through both paths and compares | unvalidated |
| A-3 | No route row writes a top-level key that is also an attribute key | the row writers and the attribute writers read on 2026-12-07 share no key | `TestRouteRowKeysDoNotCollideWithAttributes` over received, sent, local and best rows | unvalidated |
| R-1 | A reader of a flat attribute key is missed and reads nothing in silence | a looking-glass page shows a route with no next hop; an interop checker times out waiting for a value | the census rows above, the scoped functional runs, and `TestExtractRoutesLiftsNestedAttributes` | open |
| R-2 | The nested-record rule changes `display` on a command that did not ask for it | a test of `pipe_columns_test.go` goes red | the rule applies only where a command declares a nested record; `TestDisplayUndeclaredNestedRecordKeepsTieRefusal` holds today's refusal | open |
| R-3 | A row field and an attribute share a name on a later row kind | the table shows one column where the JSON holds two values | the renderer prints both, the nested one headed by the container and the name; A-3 keeps the RIB rows free of it | open |
| R-4 | The row grows and the per-row allocation of a million-route walk rises | `bestRowWriter` reuses one buffer; a route row is a map marshaled per row | the route row gains one map per row; the implementation measures `./le perf` on the route walk before and after and reports the figure | open |
| R-5 | A sibling spec edits the same declarations | `spec-show-bgp-one-name-for-the-peer-address` leaves route rows alone; `spec-show-bgp-operators-over-identity-keyed-rows` owns identity keys | this spec changes route rows and best rows only | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show bgp rib \| display prefix next-hop \| json` through `ze cli -c` | → | `showRow`, then the display selection over a declared nested record | `test/plugin/show-bgp-rib-nested-attributes.ci` |
| `show bgp rib best \| display family prefix next-hop \| json` through `ze cli -c` | → | `bestResultFor`, then the same selection | `test/plugin/show-bgp-rib-nested-attributes.ci` |
| `show bgp rib \| table` through `ze cli -c` | → | the table renderer over a declared nested record | `test/plugin/show-bgp-rib-nested-attributes.ci` |
| the looking-glass route table and `GET /api/looking-glass/routes/...` | → | `extractRoutes` | `test/plugin/lg-received-sent.ci`, `test/plugin/lg-best-table.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show bgp rib \| json` with a received route `10.0.0.0/24` from `192.0.2.1`, next hop `192.0.2.1`, AS path `65001` | the row holds `peer`, `direction`, `family`, `prefix` at the top and an object `attributes` holding `next-hop` `192.0.2.1`, `as-path` and `origin`; no attribute key is at the top | `best`, `age`, `path-id`, `add-path`, the resolvability keys and the `origin-*` keys stay at the top: each describes the route in the RIB and none is a path attribute |
| AC-2 | `show bgp rib \| advertised \| json` with a sent route | the row holds its attributes under `attributes`, `next-hop` included | `raw-nlri` and `path-id` stay at the top for the same reason |
| AC-3 | `show bgp rib best \| json` for the same prefix | the row holds `family`, `prefix`, `best-peer` at the top and `attributes` holding the same keys and values the route row of AC-1 holds | `multipath-peers` stays at the top and is absent when no path ties |
| AC-4 | a stale route, in `show bgp rib \| json` and in `show bgp rib best \| json` | both rows hold `stale` true and `stale-level` at the top, and neither holds them inside `attributes` | none: the stale mark is the RIB's state for the route, and one place is the point of the change |
| AC-5 | `display prefix next-hop \| json` after `show bgp rib` and after `show bgp rib best` | both answer rows holding `prefix` at the top and `attributes` holding `next-hop` alone | the envelope key and the row count stay; no other key survives the selection |
| AC-6 | `display family prefix next-hop` and `display next-hop origin` after `show bgp rib best` | the first answers all three fields and the second answers `attributes` holding the two | none: a requested field the row or its nested record holds is never cut |
| AC-7 | `display attributes next-hop` after either command | answers `attributes` narrowed to `next-hop`, as it does today on a best row | the explicit container form stays: an operator and a saved alias may hold it |
| AC-8 | `display uptime` after `show bgp`, and every chain of `TestDisplayAmbiguityFixRunsAndSelects` | each answers or refuses exactly as before this work | every existing refusal stays: those commands declare no nested record |
| AC-9 | `show bgp rib \| table` | the header holds `peer`, `direction`, `family`, `prefix`, `next-hop`, `path-id`, `as-path`, `origin`, `local-preference`, `med`, `community` in that order, each attribute cell showing its value, and no `attributes` column | a key no order names still prints after the declared ones, as `RegisterColumns` states |
| AC-10 | `show bgp rib best \| table` | the header holds `family`, `prefix`, `best-peer`, `multipath-peers`, then one column for each attribute, and no cell holds a sub-table of attributes | none |
| AC-11 | `display prefix next-hop \| table` after either command | a table of two columns, `prefix` and `next-hop` | none |
| AC-12 | `\| resolve \| json` after either command | `peer-name` or `best-peer-name` sits beside the peer at the top, and `next-hop-name` sits beside `next-hop` inside `attributes` | nothing else is decorated: `prefix` and `multipath-peers` are in no address-field list |
| AC-13 | the RIB's own operations `limit peer`, `prefix`, `path`, `community`, `family` and `match`, after `show bgp rib` | each keeps the routes it kept before the change | none of them reads a key's depth; a `match` on text an attribute shows still finds the row |
| AC-14 | the looking-glass route table, route detail, the three graphs, `GET /api/looking-glass/routes/...` and the RFC 8522 answer, over received, sent and best routes | each shows the next hop, AS path, origin, local preference, MED and communities of every route, as before | the birdwatcher and RFC 8522 keys stay as they are: that contract is normative |
| AC-15 | a command that declares a nested record, run with a chain that streams and with one that is bounded | both give the same selection and the same columns | none |
| AC-16 | every row writer of the RIB plugin, over a received, a sent, a local and a best route | the set of top-level keys and the set of keys under `attributes` share no name | none: a shared name would make one column stand for two values |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRouteRowNestsPathAttributes` (RIB plugin package) | AC-1, AC-2: red today, the attributes are at the top | |
| `TestBestAndRouteRowsCarryTheSameAttributes` | AC-3 | |
| `TestStaleMarkSitsAtTheTopOfBothRows` | AC-4: red today on the best row | |
| `TestRouteRowKeysDoNotCollideWithAttributes` | AC-16 | |
| `TestRibOperationsSelectTheSameRoutes` | AC-13 | |
| `TestDisplaySelectsFieldOfDeclaredNestedRecord` (command package) | AC-5, AC-6: red today, refused or cut | |
| `TestDisplayExplicitContainerStillNarrows` | AC-7 | |
| `TestDisplayUndeclaredNestedRecordKeepsTieRefusal` | AC-8 | |
| `TestTableSpreadsDeclaredNestedRecord` | AC-9, AC-10, AC-11: red today on a best row | |
| `TestNestedRecordStreamedAndBounded` | AC-15 | |
| `TestResolveDecoratesAddressInNestedRecord` | AC-12 | |
| `TestRouteCommandsDeclareAttributesNestedRecord` (RIB command package) | AC-9, AC-10: the four route commands declare it, and the best column order names the attribute keys | |
| `TestExtractRoutesLiftsNestedAttributes` (looking glass package) | AC-14: red once the row nests, until the lift is shared | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-bgp-rib-nested-attributes` | `test/plugin/show-bgp-rib-nested-attributes.ci` | an operator types the same `display` chains after `show bgp rib` and `show bgp rib best`, reads the next hop in both, and reads the same columns under `\| table` | | <!-- doc-links: ignore (file this spec plans and has not created yet) -->
| `lg-received-sent`, `lg-best-table`, `dispatch-pipe-chain-applied`, `mcp-pipe-chain-applied` and the other `test/plugin` scenarios that read a route row | `test/plugin/` | existing scenarios, converted to the nested keys with no assertion removed | |
| the interop scenarios whose checkers decode a route row | `internal/le/interoplab/bgp` | existing scenarios; each converted checker is run against its scenario by the main thread | |

## Subsystems changed
- `internal/component/bgp/plugins/rib` - the route row nests its path attributes; the stale marks sit at the top of both row kinds
- `internal/component/bgp/plugins/cmd/rib` - the four route commands declare `attributes` as the nested record of their row; the best column order names the attribute keys
- `internal/component/command` - the nested-record declaration, the display selection over it, and the table and text columns from it
- `internal/component/lg` - both row kinds take one lift of `attributes`

The test readers (interop checkers, fixtures, `.ci` scenarios) are in the census and follow in the phase that changes the writer.

### Integration Checklist
- [ ] YANG: N-A, no leaf or command changes. CLI grammar: N-A, no token changes. Pipe completeness: Yes, the nested-record declaration of the four route commands, read by `display`, `table` and `text`. Doctor check: N-A, no new problem class. Plugin declarations: N-A, the Stage 1 declaration is not changed. Discovery: `docs/architecture/api/commands.md`, "Per-command declarations", gains the declaration, which is where `ai/INDEX.md` sends a reader of command answers

### Documentation Update Checklist
- [ ] `docs/architecture/api/commands.md` ("RIB Commands", "`| display` and `| fill`", "Per-command declarations"), `docs/guide/command-reference.md` and each guide page that shows a route row: the examples and key tables follow the nested row, in the phase that changes the writer. `docs/architecture/api/birdwatcher-compat.md` is checked and stays, because the looking glass answer does not change. `./le spec citation anchors spec plan/release/fixes/spec-show-bgp-rib-best-row-top-level-fields.md` lists the anchored claims

## Design presentation

### What changes
- A route row of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` carries its path attributes under `attributes`, as a best row does.
- `stale` and `stale-level` sit at the top of both row kinds.
- A command can declare that a key of its row holds a nested record of that row. `display` then finds a field in the row or in that record, and `| table` and `| text` print the record's fields as columns. The four route commands declare `attributes`.
- The looking glass, the interop checkers, the fixtures, the scenarios and the pages follow in the same work. No flat copy of an attribute is kept.

### Before and after
- **Before, `show bgp rib | json`:** a row holds `"peer": "192.0.2.1", "prefix": "10.0.0.0/24", "next-hop": "192.0.2.1", "origin": {...}, "as-path": {...}`.
- **After:** the row holds `"peer": "192.0.2.1", "prefix": "10.0.0.0/24", "attributes": {"next-hop": "192.0.2.1", "origin": {...}, "as-path": {...}}`. A best row holds `"prefix": "10.0.0.0/24", "best-peer": "192.0.2.1", "attributes": {...}` with the same content, before and after.
- **Before, `show bgp rib best | display family prefix next-hop`:** rows of `family` and `prefix`, and no next hop. `display prefix next-hop` is refused and names `display attributes next-hop prefix`.
- **After:** both chains answer every field asked for, after `show bgp rib best` and after `show bgp rib`.
- **Table:** `show bgp rib | table` prints the same eleven columns before and after. `show bgp rib best | table` prints one cell holding a sub-table of attributes today, and one column for each attribute after.
- **A stale best path:** `"attributes": {"stale": true, "stale-level": 1, ...}` today, `"stale": true, "stale-level": 1, "attributes": {...}` after.

### Alternatives set aside
- **Flatten the best row and leave `show bgp rib` as it is.** One writer changes, no pipe mechanism is added, and the readers of `show bgp rib` do not move. It gives one row shape as well. Set aside because the decision of 2026-11-24 chose the nested shape, to separate the route's RIB facts from its path attributes.
- **A rule with no declaration: any single nested object belongs to its row.** No command would declare anything. Set aside because it changes `display` and the table of every command that answers a nested object, where a sub-table in a cell and a tie refusal are today's documented answers.
- **Leave `display` alone and document `display attributes next-hop`.** The operator still types one chain for the top of the row and another for the attributes, and the table of `show bgp rib` loses its attribute columns to one cell.
- **Keep the flat keys beside `attributes` for a time.** Two places for one fact, and `ai/rules/cli.md` forbids a kept second spelling before the first release.

### Documents departed from
none

### Choices for Thomas
- **The operator `where`.** The decision of 2026-11-24 names `display`, `where`, `resolve` and `origin`. Ze has no `where` operator. Rows are narrowed by `| match` and by the command's own `| limit`, `| prefix`, `| path` and `| community`, and all of these already work on a nested row. This design adds no `where` (recommended: a new operator is a new capability, and the fix does not need one). The other answer is a new spec for a `where <field> <value>` operator.
- **`peer` and `address` on route rows.** `spec-show-bgp-one-name-for-the-peer-address.md` asks whether route rows carry the peer's address under `address` and its configured name under `peer`, and recommends doing it in this spec. This design does not include it. Recommended: yes, here, because every reader of a route row is already converted by this work. It would add, for example, `"address": "192.0.2.1", "peer": "edge1"` where a route row answers `"peer": "192.0.2.1"` today, change `best-peer` and `multipath-peers` in the same way, and owe a new judgment of this design. The other answer is to leave the route rows' peer keys as they are.
- **The pre-policy received view.** `bgp-adj-rib-in` answers a third row kind: `next-hop` at the top, every wire attribute under `attributes`, and five of them copied to the top. This design leaves it (recommended: it shows the attributes as received, unknown ones included, and is read for another purpose). The other answer is to remove its five top-level copies in this spec so that all three row kinds agree.
- **Where the decision of 2026-11-24 is recorded.** It is recorded in this spec only. `ai/rules/documentation.md` puts an owner decision in the `## Design decisions` section of `docs/architecture/api/commands.md`, and that row is Thomas's to add.

## Implementation Steps

1. **Phase: Wiring** -- write `show-bgp-rib-nested-attributes.ci` outside `test/` first (`/ze-test`) and run it against the unchanged tree to settle A-1. Write the unit tests of the test plan and see each one red for the reason its row states.
2. **Phase: Pipe layer** -- add the nested-record declaration to the command package; make the display selection and the table and text renderers read it, on the streamed and the bounded path. No command declares it yet, so no answer changes. Update the "Per-command declarations" and "`| display` and `| fill`" sections of `docs/architecture/api/commands.md`.
3. **Phase: Rows** -- nest the attributes of the route row, move the stale marks to the top of both rows, declare `attributes` for the four route commands and name the attribute keys in the best column order. In the same phase: share the lift in the looking glass, and convert the interop checkers, the fixtures, the `.ci` scenarios and the pages that show a row.
4. **Phase: Prove** -- the scoped package tests under `ze_bgp`, the named `.ci` scenarios, `./le doc check all`, the route-walk figure of R-4 and the changed-code lint of the four packages, run by the main thread.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | df2a90c8d6 |
| Verdict | REWORK, done in this revision |
| Evidence | `selectRecord` in `internal/component/command/pipe_columns.go` no longer drops an unnamed container: it picks the record with the most requested fields and refuses an equal match |
| Evidence | `bestResultFor` and `serializeRouteItem` still place the attributes at two depths, so the defect is live |
| Evidence | `pipeCatalog` holds no `where` operator |
| Evidence | the architecture page for pipes that the skeleton cited under the `cli` folder does not exist; `docs/architecture/api/commands.md` documents the display selection |
| Evidence | the skeleton listed files to modify; they are replaced by `## Subsystems changed` |

The goal holds: one route is still described two ways. The skeleton's symptom
was stale. It said `display prefix next-hop` answers a prefix and nothing
else. The selection was rewritten since, and the chain is now refused, while a
chain that names more row fields than attribute fields still loses the
attributes in silence. The Task states the three outcomes as derived from the
code. The owner decision of 2026-11-24 stands and is designed here as
recorded, except for the operator `where`, which does not exist and is put to
Thomas. Overturning evidence: a run of the wiring scenario against the
unchanged tree that answers the next hop for all three chains.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/bgp/plugins/rib/`, the same for `internal/component/bgp/plugins/cmd/rib/`, `internal/component/command/` and `internal/component/lg/`, `./le test functional plugin`, `./le test functional ui`, and `./le go lint run scope` for each of the four packages
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
