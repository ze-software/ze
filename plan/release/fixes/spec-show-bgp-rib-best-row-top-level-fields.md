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
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

**Where the rulings this design rests on are recorded.** The decision of
2026-11-24 that both route commands nest the path attributes under
`attributes`, with nested pipe lookup, is a row of
`docs/architecture/api/commands.md`, "Design decisions" (record
`plan/records/ruling-show-bgp-rib-attributes-nested.md`, written there by
`9dd069326e`), and so is the decision of the same day that `peer` holds a
peer's configured name and `address` its IP address (record
`plan/records/ruling-show-bgp-peer-and-address-keys.md`). The 2026-12-07 rows
of the same page give each subject "one rich, logically nested data tree"
(`plan/records/ruling-cli-structured-tree-and-pipes.md`), and
`docs/architecture/cli/output-and-pipes.md`, "How to structure a command
payload so pipes work", requires one vocabulary per subject, so that a pipe
chain written for one view of a subject works on every other view. This spec
cites all of them in `## Design documents`.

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
`show bgp rib best | table` prints the attributes as a sub-table inside one
cell of each row.

**The decision.** Thomas decided on 2026-11-24 (the row cited above) that both
commands nest the path attributes under `attributes`, so that a row separates
what describes the route in the RIB (its peer, direction, prefix, best mark,
age, stale mark) from the BGP path attributes it carries, and that the pipe
operators find a field inside `attributes`. His rulings of 2026-12-07 keep that
direction: one logically nested tree per subject, one vocabulary across the
views of a subject, and no table printed inside a table cell by default.

**The work.**

1. `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` write the
   path attributes under `attributes`, as `show bgp rib best` does. Both row
   kinds hold the same attribute keys in the same place.
2. `stale` and `stale-level` describe the route in the RIB, so they sit at the
   top level of both row kinds. Today a best row carries them inside
   `attributes`.
3. A command declares that a key of its row holds a nested record of that row.
   The column selection (`| display`) then selects a field of the nested
   record as a field of the row, the column sequence (`| fill`) orders the
   nested record's fields with the row's own, and `| table` and `| text` print
   them as columns of the row. Every entry that renders an answer reads the
   declaration, on the bounded path and on the streamed record path. The four
   route commands declare `attributes`.
4. A route row and a best row name the peer the way a peer row does (D-5):
   `address` holds the peer's IP address, which a route row holds under
   `peer` and a best row under `best-peer` today, and `peer` holds the
   session's configured name, the empty string when it has none. A best row
   lists its equal-cost siblings under `multipath-addresses`, in place of
   `multipath-peers`. The four action answers of the RIB that name a peer
   (`request bgp rib inject`, `withdraw`, and the hidden `refresh-selected`
   and `refeed-local`) take the same two keys (D-6).
5. Every reader of the route rows the repository carries follows: the looking
   glass, the interop checkers, the fixtures, the `.ci` scenarios, the unit
   tests and the documentation pages.

Ze is unreleased, so the flat keys are moved outright and no second spelling
is kept (`ai/rules/cli.md`).

**The operators of the 2026-12-07 ruling.** That ruling renames `| display` to
`| select` (no duplicate name kept) and adds `| where`, `| hide`, `| get`,
`| sort`, `| depth` and `| recursive`. None of them exists yet (`pipeCatalog`,
`internal/component/command/pipe_catalog.go`), and
`plan/post-release/features/spec-cli-pipe-column-modifiers.md` builds them.
This spec builds none of them and renames nothing. It adds the declaration that
tells a row operator which nested record belongs to the row; the column
selection reads it under whichever name it carries, and the operators that
spec adds read the same declaration. The `where` of the 2026-11-24 ruling is
therefore decided by the 2026-12-07 row and built there, not here.

**D-5, how a route row names its peer (decided 2026-12-08; it was the one
choice put to Thomas).** A route row holds the peer's IP address under `peer`,
and a best row under `best-peer`. The records settle the names, so the
question is not asked (`ai/META-DECISIONS.md`, "Look for the information
before asking Thomas"):

- The 2026-11-24 row of `docs/architecture/api/commands.md` on `peer` and
  `address` gives `peer` the configured peer name and `address` the peer's IP
  address, and forbids a peer row holding the IP under `peer`. Its record
  reads it as one key with one meaning for each fact.
- "One vocabulary per subject" (`docs/architecture/cli/output-and-pipes.md`,
  "How to structure a command payload so pipes work") forbids this rename by
  name: "Never rename `address` to `peer`". Inside the `show bgp rib` subject
  it binds the route row and the best row to one key for the peer, and
  `show bgp adj-rib-in`, which `spec-show-bgp-structured-tree` folds into that
  subject, already names its rows' peer `address`
  (`spec-show-bgp-operators-over-identity-keyed-rows`, D-2).
- What leaving the route rows would cost: once
  `spec-show-bgp-one-name-for-the-peer-address` lands, a `peer` that holds a
  name on a peer row and an address on a route row is one key with two
  meanings, which the 2026-11-24 row's record excludes, and `| resolve` would
  name the same fact `peer-name` on one view and `address-name` on the other.

So a route row holds the peer's IP address under `address`, and the session's
configured name under `peer`, the empty string when the session has none, as
a peer row writes it (`spec-show-bgp-one-name-for-the-peer-address`, its
AC-8). The key is written on every row because the 2026-11-24 row forbids a
row "carrying one of the two facts without the other": a row that left `peer`
out would carry the address alone, and a table or a projection would read two
row shapes in one answer. (This text left the key out for an unnamed session
until 2026-12-08; it was aligned with that spec, whose reading the row's words
support.) The RIB already keeps that name for each session
(`recordPeerName`). A best row describes the best path and names that path's
peer with the same two keys, in place of `best-peer`, so a chain written for a
route row reads the best row too; its equal-cost siblings are a list of
addresses, `multipath-addresses`. `| resolve` and `| origin` decorate
`address` (`address-name`), as on a peer row. What stays:

- `| limit peer <selector>` keeps its key. It names the peer the selector
  selects, by name or by address (`selectsPeer`), not a row field, and
  `spec-show-bgp-structured-tree` spells it so on every subject. Its parser
  compares the key with the row-key constant today
  (`parseLimitPeerOperation`), so the keyword gets a constant of its own.
- The RIB metrics keep their `peer` label: a label name is not a row key
  (`rib.go`, `metricLabelPeer`).

**D-6, the RIB's action answers follow (decided 2026-12-08 by the main
session).** Four answers of the RIB name a peer, each through `rowKeyPeer`,
the constant `showRow` writes, and each with the IP under `peer`:
`request bgp rib inject` (`injectRoute`) and `request bgp rib withdraw`
(`withdrawRoute`), which echo the peer argument as the caller gave it (an IP
address: both refuse anything else with `netip.ParseAddr`), and the hidden
internal `request bgp rib refresh-selected` (`refreshSelected`) and
`request bgp rib refeed-local` (`refeedLocal`, both its answers, with no
direct row and with rows rebuilt), which answer the destination's address
beside its `owner` and `session`. The earlier text of this spec kept them out
of the rename as "not route rows" (AC-21 before 2026-12-08). That line was
this spec's own scope boundary, never a ruling, and the reading D-5 rests on
reaches these answers word for word: the 2026-11-24 row's record gives each
fact one key with one meaning, so `peer` cannot hold an address in a RIB
answer while it holds a name in every view, and
`spec-show-bgp-one-name-for-the-peer-address` decides the action answers of
the BGP peer command package the same way (its D-2, and its D-4 for these
four). So the question is not put to Thomas (`ai/META-DECISIONS.md`, "Look
for the information before asking Thomas"), and each of the four answers
names the IP `address`, with the value it holds under `peer` today, and the
configured name `peer`:

- `refresh-selected` and `refeed-local` name the configured name of the
  session they act on, read by owner from the names `recordPeerName` keeps
  (`peerNames[req.owner]`), the empty string when it has none.
- `inject` and `withdraw` file the route under an address label, with no
  session needed ("The peer address is a label", the `inject` rpc of
  `ze-rib-api`). They name the configured name of the session the RIB knows at
  that address (the owner whose observed address, `peerAddressLocked`, is that
  address, then its entry in `peerNames`), the empty string when no session
  there has one. The config refuses two peers
  with one remote IP (`checkDuplicateRemoteIPs`), so at most one configured
  peer holds the address; A-6 covers a removed peer the RIB still retains.

Example: `request bgp rib withdraw 192.0.2.1 ipv4/unicast 10.0.0.0/24`, with
a session `edge1` at `192.0.2.1`, answers `"address": "192.0.2.1", "peer":
"edge1"` where it answers `"peer": "192.0.2.1"` today. The `ze-rib-api`
module declares the `inject` and `withdraw` outputs: each output `peer`
(an `ip-address`) becomes `address`, and an output `peer` holding the name is
added. `rowKeyPeer` is therefore split two ways: the route row, the best row
and the four action answers write `address` and `peer` through the row-key
constants, and the `limit` keyword reads its own constant (above), which keeps
the selector word `peer`.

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
- [ ] `docs/architecture/api/commands.md` - "`| display` and `| fill`: the operator's own answer", "Per-command declarations: what a command says about itself" and the 2026-12-07 rows of "Design decisions"
  → Decision: without a named container, the record holding the most requested fields wins and an equal match is refused
  → Decision: the 2026-11-24 rows: path attributes nested under `attributes` on both route commands, with nested pipe lookup; `peer` the configured name and `address` the peer's IP address
  → Decision: `| select` replaces `| display` and no duplicate name is kept; the rename belongs to `spec-cli-pipe-column-modifiers`, so this spec extends the operator that exists and adds no name
  → Constraint: selection is applied to the data before formatting, so JSON and text keep the same fields; the structured formats keep the answer's shape
- [ ] `docs/architecture/cli/output-and-pipes.md` - "How to structure a command payload so pipes work", "Depth-limited rendering, nested summaries, and lazy evaluation", "Horizontal screen-width fitting and table orientation", "The pipe language: Nushell, but simpler"
  → Constraint: one vocabulary per subject: a pipe chain written for one view of `show bgp rib` works on its other views, so the route row and the best row hold the attributes under one key
  → Constraint: default rendering stops at a bounded depth and never prints a table inside a cell; a declared nested record is part of its row, so its fields render at the row's depth and are not summarized away
  → Constraint: width fitting belongs to the renderer and never changes a structured format; the spread columns are ordinary columns to it
- [ ] `ai/rules/cli.md` - JSON keys and retired spellings
  → Constraint: JSON keys are kebab-case, and a retired spelling is replaced outright with no alias

**Key insights:** (minimal context to resume after compaction)
- `enrichRouteMapFromEntry` and `enrichRouteMapFromRoute` write into whatever map they are given; the best row gives them a separate map and the route row gives them the row itself. That one difference is the defect.
- `resolveJSON` already walks into nested maps, so `| resolve` and `| origin` need no change for a nested `next-hop`.
- The looking glass already lifts the best row's `attributes` to the top of the row (`normalizeBestPathRows`); after this work both row kinds take that one lift.
- `| table` prints a nested object as a sub-table inside one cell today. Without the nested-record declaration, nesting would cost `show bgp rib | table` its next-hop and AS-path columns.
- Every render entry builds its `tableStyle` through `tableStyleForCommand` or `tableStyleForWords`, so a declaration carried on the style reaches all of them; the two selection functions receive only the `columnRequest` today, so they must be handed the declaration.
- `| fill` orders columns through `tableStyle.orderKeys`, which reads the record's key set: the nested fields must be in that key set before it runs.

## Current Behavior

**Source files read:**
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline_best.go` - `bestResult` carries the JSON keys `family`, `prefix`, `best-peer`, `multipath-peers` and `attributes`; `bestResultFor` hands `enrichRouteMapFromEntry` a separate map and stores it under `attributes`; `bestRowJSON` and `bestRowWriter.record` both encode that value
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline.go` - `serializeRouteItem` seeds a row with `family` and `prefix` and calls `enrichRouteMapFromEntry` (received route) or `enrichRouteMapFromRoute` (sent route) against that same row; for a sent route it writes `next-hop` itself; `showRow` adds `peer` (the row-key constant `rowKeyPeer`, holding `item.Peer`, the peer's address), `direction` and the three `origin-*` keys of a local route. `parseLimitPeerOperation` accepts `limit peer <selector>` by comparing its key with that same constant, and refuses any other key
- [ ] `internal/component/bgp/plugins/rib/rib_peer_name.go` - `recordPeerName` keeps the configured name a state event states for each session, keyed by owner, and removes it when the session has none; `selectsPeer` matches a name selector against that name and any other selector against the session's address
- [ ] `internal/component/bgp/plugins/rib/rib.go` - `metricLabelPeer` is the Prometheus label `peer`, kept apart from the JSON row keys by its own constant
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - `injectRoute` and `withdrawRoute` parse the peer argument with `netip.ParseAddr`, refuse anything else, and answer it as given under `rowKeyPeer` beside `injected` or `withdrawn`, `family` and (withdraw) `existed`; `refreshSelected` answers `req.peer.String()` under `rowKeyPeer` beside `owner`, `session`, `family` and `settled`
- [ ] `internal/component/bgp/plugins/rib/rib_replay.go` - `refeedLocal` answers `req.peer.String()` under `rowKeyPeer` beside `owner`, `session`, `family` and `rebuilt`, in both its answers (no direct row, rows rebuilt)
- [ ] `internal/component/bgp/plugins/rib/yang/ze-rib-api.yang` - the `inject` and `withdraw` rpcs declare an output leaf `peer` of type `zt:ip-address`, "The peer address the route was filed under, echoed as given"; `inject` describes its peer as "a label; no live BGP session required"
- [ ] `internal/component/bgp/reactor/reactor_readvertise.go` - `dispatchBoundFamilyCommand`, the sender of `refresh-selected` and `refeed-local`, reads only the status of the answer (`status, _, err :=`) and discards its data
- [ ] `internal/component/bgp/config/resolve.go` - `checkDuplicateRemoteIPs` refuses two configured peers with one remote IP
- [ ] `internal/component/bgp/plugins/rib/rib_attr_format.go` - `enrichRouteMapFromEntry` writes `stale` and `stale-level`, then `next-hop` as a plain string, then `origin`, `as-path`, `med`, `local-preference`, `community`, `large-community` and `extended-community`, each as an object holding `value` and the three flag booleans; `enrichRouteMapFromRoute` writes the same seven attribute objects for a sent route
- [ ] `internal/component/command/pipe_columns.go` - `columnRequest` holds what `| display` named and the `| fill` way (`fillNone`, `fillDefault`, `fillAlpha`) with `reverse`; `columnsInChain` builds it from the chain alone, with no command; `applyDisplaySelect(input, request)` selects on the bounded path; `selectRecord` counts the requested fields a record holds, then searches every unrequested key for a nested record: a nested record with more matches replaces the row, one with as many is refused through `displayAmbiguousError`, and a requested key that holds a container chooses its record explicitly
- [ ] `internal/component/command/pipe_table.go` - `tableStyle` carries `orders`, `request`, `values` and `labels`; `tableStyleForCommand(path)` and `tableStyleForWords(words)` are the only two constructors; `tableStyle.orderKeys` sends a record's key set through `declaredKeys` (no display, no fill), returns the displayed keys alone (display without fill), or appends `fillKeys` (display with fill), which sorts the rest by name for `fill alpha`, by the best-matching declared order for a bare `fill`, and reverses for `reverse`; `renderList` makes one column per key of the rows; `cellFromField` shows a declared child of an object-valued field (`RegisterTableColumnValues`); `cellFromValue` renders any other object as a sub-table inside the cell
- [ ] `internal/component/command/pipe.go` - `processPipesChecked` and `processStreamPipes` build their style with `tableStyleForCommand`; `applyPipesStyled` calls `applyDisplaySelect(result, style.request)` unless the op is marked `selectionApplied`
- [ ] `internal/component/command/pipe_records.go` - `applyPipesRecords(input, fields, records)` parses the command, builds `columnsInChain(ops)` and calls `recordsSelected(records, request, fields)`, which selects self-describing rows one at a time and positional rows through the head schema (`positionalDisplayFields`); it builds no table style
- [ ] `internal/component/command/render_records.go` - `RenderRecords` builds `tableStyleForCommand(command)`, runs `applyPipesRecords`, then `renderOps` marks a display as `selectionApplied` so the renderer reads its column order without selecting a second time
- [ ] `internal/component/command/render_counted_document.go` - `prepareDocumentPipes` builds the counted-document plan's style with `tableStyleForCommand`
- [ ] `internal/component/command/stream_line.go` - the stream line builds its style with `tableStyleForCommand` at two sites
- [ ] `internal/component/command/dispatch_line.go` - the dispatch line builds its style with `tableStyleForWords` when the residual chain holds a table or text format
- [ ] `internal/component/command/column_order.go` - `RegisterColumns`, `RegisterTableColumnValues` and `RegisterTableColumnLabels` each keep one declaration per command path in a `newDeclarationRegistry`
- [ ] `internal/component/command/pipe_resolve.go` - `resolveJSON` walks every nested map and list, and adds `<key>-name` beside a declared address field wherever it finds one
- [ ] `internal/component/command/pipe_catalog.go` - `pipeCatalog` holds the generic operators; none is named `where`, `select`, `hide`, `get`, `sort`, `depth` or `recursive`
- [ ] `internal/component/bgp/plugins/cmd/rib/rib.go` - `registerPipeFilters` declares the eleven columns of `show bgp rib`, the `value` child of seven attribute columns for four route commands, and `peer` and `next-hop` as address fields; `registerRibAnswerShapes` declares the same for `show bgp peer rib`, and for `show bgp rib best` the columns `family`, `prefix`, `best-peer`, `multipath-peers`, `attributes` and the address fields `best-peer` and `next-hop`
- [ ] `internal/component/lg/handler_ui.go` - `extractRoutes` passes `routes` rows to `normalizeRouteRows` and `best-path` rows to `normalizeBestPathRows`; the second lifts every key of `attributes` to the top of the row, and both unwrap the attribute objects
- [ ] `internal/component/lg/handler_api.go` - `transformRoutes` reads `next-hop`, `med`, `origin`, `as-path`, `local-preference` and the three community keys from the top of the rows `extractRoutes` answers
- [ ] `internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go` - `prePolicyViewPath.row` writes a third row kind: `next-hop` at the top, every wire attribute under `attributes`, and five of them copied to the top as well
- [ ] `internal/test/fixture/ui_fixture_display_fill_filtered_command.go` - lines 238-292 run `show bgp rib | text`, `| display prefix | text`, `| display prefix | fill alpha | text` and `| prefix 10.10 | display prefix | text`, and assert that the fill brings back every column of the bare table, led by `prefix`, the rest in name order

**Behavior to preserve:**
- Every answer keeps its envelope key (`routes`, `best-path`), its row count and its row order.
- Each attribute keeps its key and its value: `next-hop` a plain string, the seven others an object holding `value`, `optional`, `transitive` and `partial`.
- `direction`, `family`, `prefix`, `path-id`, `add-path`, `raw-nlri`, `best`, `age`, the resolvability keys, `ineligible-reason` and the three `origin-*` keys stay at the top of a route row. `family` and `prefix` stay at the top of a best row. The peer's address stays at the top of both, under its new key.
- `| limit peer <selector>` keeps its key and selects the same routes, by name or by address.
- The RIB metrics keep their `peer` label.
- The RIB's own pipe operations (`limit`, `prefix`, `path`, `community`, `family`, `match`, `count`, `histogram`, `graph`, `detail`, `totals`) keep selecting the same routes: they read the route and the row's bytes, never a key's depth.
- `| resolve` and `| origin` keep decorating the peer's address and `next-hop`; the address is declared under its new key, `address`.
- `display` and `fill` over a command that declares no nested record select, order and refuse exactly as they do today.
- The rendered table of `show bgp rib` keeps its eleven declared columns in their order, the first of them now headed `address` where it was headed `peer`; one column is added before it, `peer`, the configured name (D-5); and `| fill alpha` after it still brings back every column of the bare table in name order.
- The birdwatcher and RFC 8522 answers the looking glass serves keep every key and value.
- The pre-policy received view of `bgp-adj-rib-in` is not touched.

**Behavior to change:**
- A route row carries its path attributes under `attributes`.
- A best row carries `stale` and `stale-level` at its top level.
- A route row holds the peer's address under `address` and the session's configured name under `peer` (the empty string for a session with none); a best row holds the same two keys for its best path, and `multipath-addresses` in place of `multipath-peers`. No row holds the address under `peer` or `best-peer`.
- The four RIB action answers that name a peer (`inject`, `withdraw`, `refresh-selected`, `refeed-local`) hold the address under `address` and the configured name under `peer` (D-6); the `ze-rib-api` outputs of `inject` and `withdraw` declare both.
- `display` over the four route commands answers every requested field, whether the row or its `attributes` holds it, and `fill` orders the attribute fields with the row's own.
- `show bgp rib best | table` prints one column for each attribute.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Attribute writers | `internal/component/bgp/plugins/rib/rib_attr_format.go` `enrichRouteMapFromEntry`, `enrichRouteMapFromRoute` | Write the attributes into the map they are given | extends: every caller gives them the `attributes` map; the stale marks leave `enrichRouteMapFromEntry` for the row writers |
| Best row | `rib_pipeline_best.go` `bestResult`, `bestResultFor` | Nests the attributes | extends: gains the two stale keys at the top; its nesting is the shape both rows take |
| Route row | `rib_pipeline.go` `serializeRouteItem`, `showRow` | Writes the attributes flat | replaces: the flat write is removed and the attributes are nested, with no second copy at the top |
| Per-command declarations | `internal/component/command/column_order.go` `newDeclarationRegistry`, `RegisterColumns`, `RegisterTableColumnValues`; `docs/architecture/api/commands.md`, "Per-command declarations" | Hold what a command says about its answer, by command path | extends: one more declaration in the same registry kind, the nested-record declaration. No new registry mechanism |
| Table style | `pipe_table.go` `tableStyle`, `tableStyleForCommand`, `tableStyleForWords` | Carries a command's declarations to the renderer; every render entry (`processPipesChecked`, `processStreamPipes`, `RenderRecords`, the counted-document plan, the two stream-line sites, the dispatch line) builds it through one of the two constructors | extends: the style carries the nested-record declaration, filled by both constructors, so every entry inherits it with no edit at the entry |
| Table column values | `RegisterTableColumnValues`, read by `tableStyle.cellFromField` | Shows the `value` child of an attribute object in a cell | extends: applies unchanged to a column that comes from the nested record |
| Display selection | `pipe_columns.go` `applyDisplaySelect`, `selectRecord`; `pipe_records.go` `recordsSelected` | Choose one record by the most requested fields, refuse an equal match; they receive the `columnRequest` and no command | extends: both receive the declaration from the style of their entry (the bounded path from `applyPipesStyled`'s style, the record path from the style `RenderRecords` already built), and a declared nested record is part of the row. Every other nested value keeps today's rule |
| Column sequence (`\| fill`) | `pipe_columns.go` `columnRequest.fill`, `parseFill`; `pipe_table.go` `tableStyle.orderKeys`, `declaredKeys`, `fillKeys`, `bestColumnOrder` | Orders a record's columns: displayed first, then the rest by name, by the declared order, or reversed | extends: the nested record's fields join the record's key set before `orderKeys` runs, so the displayed fields, the remainder and the declared order are judged over the spread key set. The ordering rules are unchanged |
| Table rows | `pipe_table.go` `tableStyle.renderList`, `renderRecordWithHeadings` | One column per top-level key | extends: the fields of a declared nested record are columns of the row |
| Address decoration | `pipe_resolve.go` `resolveJSON`, `pipe_origin.go` | Walk nested maps and decorate declared address fields | does not apply: they reach a nested `next-hop` today and need no change; an acceptance criterion holds it |
| Explicit container in a display | `selectRecord`, the `explicit` branch | `display attributes next-hop` keeps the named container narrowed | does not apply as the fix: it makes the operator type a different chain for each row depth, which is what the decision removes. It keeps working |
| Command-owned pipe operation | `pipe_catalog.go`, the `override` of `display` | Lets a command replace a row operator with its own | does not apply: the output formats cannot be replaced by a command, so a RIB-owned `display` would still leave `\| table` with one `attributes` cell |
| The 2026-12-07 operator set (`\| select`, `\| where`, `\| hide`, `\| get`, `\| sort`, `\| depth`, `\| recursive`, width fitting) | `plan/post-release/features/spec-cli-pipe-column-modifiers.md`; `docs/architecture/cli/output-and-pipes.md`, "The pipe language: Nushell, but simpler" | Not built: the page marks them Target | does not apply here: that spec builds and renames them. The declaration this spec adds is the field lookup they read, so a field inside `attributes` is a field of the row to each of them; this spec builds none and keeps no duplicate name |
| Looking-glass row normalizer | `internal/component/lg/handler_ui.go` `normalizeBestPathRows` | Lifts `attributes` to the top of a best row | extends: `normalizeRouteRows` takes the same lift, through one shared step |
| Peer naming of the `show bgp` peer rows | `docs/architecture/api/commands.md`, the 2026-11-24 row on `peer` and `address`; built for peer rows by `spec-show-bgp-one-name-for-the-peer-address` | `peer` is the configured name and `address` the IP address on a peer row | extends to the route rows and the best row: the same two keys with the same meanings (D-5) |
| The RIB's record of session names | `rib_peer_name.go` `recordPeerName`, read by `selectsPeer` | Keeps each session's configured name for the name selector | extends by use: the row writers read it to write `peer`; no second record of the name is kept |
| The `limit` key | `rib_pipeline.go` `parseLimitPeerOperation` | Accepts the key `peer` by comparing it with the row-key constant | extends: the key stays `peer` under a constant of its own, so renaming the row key leaves the operation unchanged |
| Stage 1 answer-shape declaration | `rpc.CommandDecl` (`Shape`, `Columns`, `AddressFields`) | Lets an external plugin declare its answer | does not apply: the route commands are declared by the builtin RIB command package, and `RegisterTableColumnValues` and the labels are registry-only in the same way. No `pkg/` field is added until a plugin needs one |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "The command registry and its declared answer shapes, the YANG schema, the JSON format" | agrees | The move is deliberate, every reader the repository carries is converted in the same work, and the pages that show the rows change with it |
| `ai/doors/commands-cli.md` | Where it sits | the door covering `internal/component/command` | "it must hold no knowledge of any one owner" | agrees | The pipe layer gains a declaration kind and reads it; the word `attributes` is written only by the RIB command package |
| `ai/doors/api-surfaces.md` | Who depends on it from outside | the door covering `internal/component/lg` | "which is normative: endpoints, envelope, snake_case keys" | agrees | The looking glass changes only where it reads the attributes; the answers it writes keep every key |
| `ai/doors/bgp-plugins.md` | Where it sits | the door covering `internal/component/bgp/plugins` | "Every one can run in another process." | agrees | The row bytes are the whole contract between the RIB plugin and the pipe layer, and the declaration is made in the daemon by the builtin command package |
| `docs/architecture/cli/output-and-pipes.md` | How to structure a command payload so pipes work | the section the design relies on for one row shape across the views of `show bgp rib` | "Use the same kebab-case field name across every view of a subject." | agrees | The route row, the peer route row, the protocol route row and the best row hold every attribute under the one key `attributes` with the same names, and name the peer with the same two keys, `address` and `peer` (D-5), so a chain written for one answers on the others. The rule's own example, "Never rename `address` to `peer`", is the rename D-5 undoes |
| `docs/architecture/cli/output-and-pipes.md` | Depth-limited rendering, nested summaries, and lazy evaluation | the section the design relies on for how a nested object renders | "Default rendering stops at a bounded nesting depth" | agrees | The declared nested record is part of its row, so its fields render at the row's depth as columns, never as a table in a cell; `show bgp rib best \| table` loses its sub-table cell. The depth limit and its summaries are built by `spec-cli-pipe-column-modifiers`, which reads the same declaration |
| `docs/architecture/cli/output-and-pipes.md` | Horizontal screen-width fitting and table orientation | the section the design relies on for the width of the spread table | "therefore adapt layout to the terminal width" | agrees | The spread attribute columns are ordinary columns to the renderer; a best table gains the columns a route table already prints, and the width fitting, when built, measures them like any other. No structured format changes shape |
| `docs/architecture/cli/output-and-pipes.md` | The pipe language: Nushell, but simpler | the section the design relies on for the operators that read the declaration | "keeps specific columns inside each row" | agrees | Column selection keeps fields of a row, and a declared nested record's fields are fields of the row; `\| get attributes` stays the way to re-root the record alone once it is built |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No command path, selector or pipe operation is added or renamed; the change is inside the rows and in how two existing operations read them |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "Every pipe operation has a generic implementation that works on any answer" | agrees | `display` and `fill` stay the generic implementations and still work on any answer; they read a declaration of the command, as `resolve` reads the address fields, and no command replaces them |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | Restart, reboot and restore are not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "a list holding a single object renders vertically as key-value rows" | agrees | A single route row still renders as key-value rows, with the nested record's fields among them; no sibling list moves, and `\| json`, `\| yaml`, `\| ndjson` and `\| raw` write the nested row as the command answered it |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "never subcommands under `show bgp peer`" | agrees | No subcommand is added; `show bgp peer rib` keeps its path and its declarations |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | No interface command is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "they change the machine's state directly, in place of the Unix commands" | agrees | No interface command is added or removed, on the shell or in the CLI |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | A route row becomes logically nested, the route's RIB facts at the top and its path attributes under `attributes`, as the best row already is. No view subcommand is added; folding `show bgp rib best` and `show bgp rib protocol` into pipes over `show bgp rib`, and `show bgp peer rib` into `show bgp`, is `spec-show-bgp-structured-tree`'s work (its layout items 3 and 1), which this uniform row serves. The sub-table that `show bgp rib best \| table` prints in a cell today is what the row's "table-in-table" forbids, and this design removes it |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Generic row filtering and shaping follow a simpler Nushell-inspired set" | agrees | No operator is added, renamed or kept under a second name. The column selection is extended under the name it has today, and the rename to `\| select` with `\| where`, `\| hide` and `\| sort` is `spec-cli-pipe-column-modifiers`'s work; each of them finds a field inside `attributes` through the declaration this spec adds. No single-key pipe is added; the RIB's own operations keep their names until `spec-show-bgp-structured-tree` folds them |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | The design adds no width rule and no orientation; the spread columns are the same kind of column the width fitting will measure. `\| json`, `\| yaml`, `\| ndjson` and `\| raw` keep the nested row, whatever the width |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Uniform route payload shape and pipe lookup" | agrees | This is the decision the design builds: the route rows of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` nest their path attributes under `attributes` as the best row does, the route's RIB facts stay at the top of both, and the nested-record declaration lets the row operators find a field inside `attributes` (AC-1 to AC-6). `resolve` and `origin` reach a nested field today (AC-12). `display` is extended under its current name; `where` and the rename to `select` are built by `spec-cli-pipe-column-modifiers` over the same declaration (R-6) |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "holds the configured peer name" | agrees | The route rows, the best row and the RIB's four action answers take the same two keys with the same meanings (D-5, D-6): `address` the peer's IP address, `peer` the configured name, the empty string when the session has none, so no row carries one fact without the other. No row holds the IP under `peer` or `best-peer` (AC-19). The row names five peer-row commands and no route row; D-5 extends it to the route views by "One vocabulary per subject", and changes no peer row, which `spec-show-bgp-one-name-for-the-peer-address` converts |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "Keep the raw IP address as the map key" | agrees | No answer here is a map keyed by identity: route rows and best rows are lists under `routes` and `best-path`, so no key is rewritten, and `\| resolve` writes `address-name` inside the row beside `address` |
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
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement" | agrees | What Ze advertises is not touched: the change is in the rows a show command answers. A route's `community` keeps its value, LLGR_STALE included, now under `attributes`, and the stale mark the RIB holds moves to the top of the row |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped by the Suppress" | agrees | The GR egress filter and `send-community` are not touched; a sent row shows the communities as they were sent, under `attributes` |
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
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | One YANG module changes, `ze-rib-api` (the `inject` and `withdraw` output leaves, D-6), and its precompiled declarations are regenerated by the build from the changed source; nothing reads a precompiled schema past that change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG file is added or tracked: the `ze-rib-api` change is to its `.yang` source, and the generated `compiled.go` stays in the local cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | Key handling is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "are X's configuration" | agrees | No config node is added or moved: the only YANG change is two output leaves of the RIB's own `inject` and `withdraw` rpcs in its `ze-rib-api` module (D-6), the RIB's settings for no other feature; the nested-record declaration is a registration of the command package, not config |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BGP's BFD leaves are not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | No BFD client grammar is touched |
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
2. The plugin walks the routes, applies its own operations to each route, and writes one row for each route that remains: `showRow` for a route row, `bestResultFor` for a best row. Each row holds the route's own facts at the top and its path attributes under `attributes`. Both rows cross as self-describing items, with no positional head schema.
3. The rows cross to the daemon as records of the answer protocol.
4. The entry that receives the answer builds its table style through `tableStyleForCommand` or `tableStyleForWords`; the style now carries the command's nested-record declaration beside its column orders, column values and labels.
5. The pipe layer runs the rest of the chain. The column selection reads the declaration from that style, on the bounded path (`applyPipesStyled` to `applyDisplaySelect`) and on the record path (`RenderRecords` to `applyPipesRecords` to `recordsSelected`), and selects a requested field from the row or from its nested record. `resolve` and `origin` decorate the declared address fields at any depth.
6. A structured format (`| json`, `| yaml`, `| ndjson`, `| raw`) writes the rows as they are, nested. `| table` and `| text` read the same style: the nested record's fields join the row's key set, `orderKeys` orders that key set for the display, the fill and the declared order, and each field prints as a column of the row.
7. The looking glass lifts `attributes` to the top of each row it received, then builds its pages and its birdwatcher answer from the lifted row.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| RIB plugin to pipe layer | record rows over the answer protocol; the row's JSON is the contract | No |
| RIB command package to pipe layer | the nested-record declaration, by command path, carried on the table style | No |
| Daemon to looking glass, REST, gRPC, MCP, SSH and web clients | the JSON answer | No |

### Changed-Wire Census

**Search evidence:** three searches with no cut-off, run on 2026-12-08, each
over `internal`, `cmd`, `pkg`, `scripts`, `test` and `website/src`, in Go,
`.ci`, `.et`, `.wb`, Python, shell, templ, JavaScript and TypeScript files.

- **S1, senders:** the strings `show bgp rib`, `bgp rib best`,
  `show bgp peer ... rib` and `"best-path"`. The interop checkers name the
  envelope keys through `zeRIBRowsKey` and `zeBestPathRowsKey`
  (`internal/le/interoplab/bgp/ze_piped_rows.go`), and every checker that uses
  them also sends a route command, so S1 holds them. 345 files: 90 `.ci` and
  255 Go, 119 of them tests.
- **S2, attribute readers:** inside S1, a JSON struct tag, a map index or a
  quoted JSON key text naming `next-hop`, `as-path`, `local-preference`, `med`,
  `origin`, `community`, `large-community`, `extended-community`, `stale` or
  `stale-level`: 66 files. Outside S1, the same tags under
  `internal/le/interoplab`, `internal/test/fixture`, `internal/chaos`,
  `internal/le/test` and `cmd`, to find a decoder fed by a command string held
  elsewhere: it found only decoders of other answers, listed below the table.
- **S3, rendered readers:** inside S1, a route command followed by `| table`,
  `| text`, `| display` or `| fill` (4 Go and `.ci` files), and every `.ci`
  stage-script line `has ... show bgp rib ... =>` (8 `.ci` files).

- **S4, peer-key readers (D-5), run on 2026-12-08 after D-5 was decided:**
  inside S1 (348 files on that day), a JSON struct tag, a map index or a quoted
  JSON key text naming `peer`, `best-peer` or `multipath-peers`, or a Go field
  `BestPeer` or `MultipathPeers`: 127 files. Each hit was read at the command
  it decodes; a hit that decodes a peer row, an event's `peer` object, a
  command parameter, an action answer of the RIB (the revalidation record of
  `bgp_best_route_retained_validation.go`) or a Prometheus label is not a
  route-row reader and is left out. Positive controls: `bestResult`
  (`json:"best-peer"`) and `check_srv6_resolvability.go` (`json:"peer"` and
  `json:"best-peer"` in one file). The readers are the D-5 rows at the end of
  the table. The rows above judge the attribute and stale keys; where a
  reader among them also reads a peer key, the D-5 rows govern that key.

- **S5, action-answer readers (D-6), run on 2026-12-08 after D-6 was
  decided:** two searches over `internal`, `cmd`, `pkg`, `test` and
  `website/src`, in Go, `.ci`, `.et`, `.wb`, Python, shell, JavaScript and
  TypeScript files, with no cut-off. (a) The senders of `inject` and
  `withdraw`: the strings `bgp rib inject`, `bgp rib withdraw`,
  `rib inject ` and `rib withdraw `, 54 files; in each, a quoted JSON key
  text, a map index, a struct tag or the constant naming `peer`, read at the
  command it decodes: three hits read an inject, withdraw or refeed answer
  (the reader rows below), and every other hit decodes an event's `peer`
  object, a route row (the D-5 rows), or another command's answer: a BFD
  session and a list of peers with their processes in `plugin_fixture_02.go`,
  an RPKI status row in `plugin_fixture_14.go`. (b) The
  senders of the hidden commands: `refresh-selected`, `refeed-local`,
  `RefreshSelectedCommand` and `RefeedLocalCommand`, 23 files, each read: the
  reactor's sender, its tests' fakes, the RIB's own tests, two `.ci`
  scenarios and their fixture, which read no answer, and help, catalog and
  comment text. A search of `docs` for an inject or withdraw answer found no
  example that shows its keys. Positive controls: `TestInjectRoute_Basic`
  (`"peer":"10.0.0.1"`) and `dispatchBoundFamilyCommand`.

Positive controls: S1 found `rib_pipeline_best.go`, the writer of
`best-path`, and `check_srv6_resolvability.go`, a decoder that names neither
command in its decoder. Every call of `enrichRouteMapFromEntry`,
`enrichRouteMapFromRoute`, `serializeRouteItem`, `showRow` and `bestResultFor`
was listed. The documentation pages that show a route row were found by the
same key search over `docs` and `website/src`: seven pages, listed in the
Documentation Update Checklist. No Python or shell file outside a `.ci`
scenario was found. The files of S1 that are in none of the rows below send a
route command and read no attribute key: they count rows, match a prefix or a
peer, or name the command in a help, catalog, completion, authorization or
usage table.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|---------------------------------------|
| route-row keys of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` | writer | `rib_pipeline.go` `serializeRouteItem`, `showRow`, with `rib_attr_format.go` `enrichRouteMapFromEntry` and `enrichRouteMapFromRoute` | attributes written into the row map | migrates: attributes under `attributes`; `stale` and `stale-level` written at the top by the row writer |
| same | writer | `rib_pipeline_detail.go`, the caller of `showRow` | builds its row from `showRow` | migrates with `showRow`; the keys it adds stay at the top |
| same | reader | `cmd/rib/rib.go` `registerPipeFilters`, `registerRibAnswerShapes`; `cmd/peer/summary_test.go` line 1203 and `plugin_fixture_command_catalog.go` `catalogRibColumns`, which read the declared column list | column orders, table column values, address fields | migrates: the attribute names and the order stay, the four route commands gain the nested-record declaration, and the peer column and address field are renamed by the D-5 rows |
| same | reader | `internal/component/lg/handler_ui.go` `extractRoutes`, `normalizeRouteRows`, and through them `handler_api.go` `transformRoutes`, `handler_rfc8522.go`, `graph.go`, `graph_nexthop.go`, `graph_trace.go` | read the attributes at the top of the normalized row | migrates: `normalizeRouteRows` lifts `attributes`; the readers behind it are unchanged |
| same | reader | `internal/le/interoplab/bgp/check_rfc2545_neighbor_flip.go` `requireNeighborFlipRetained` (sent rows), `check_llgr.go` `llgrReceivedRoutesPresent`, `check_fib_depth.go` `requireZeReceivedCandidates` | struct field tagged `next-hop`, decoded through `decodeZePipedRows` from `routes` | migrates: each reads `next-hop` inside `attributes` |
| same | reader | `internal/test/fixture/plugin_fixture_13_rib.go` `asPathText13`; `internal/test/fixture/rfc4271_prospective_readers.go` (the `routes` struct of `show bgp rib \| received`) | map index `as-path`; struct tags `next-hop`, `local-preference`, `origin`, `as-path` | migrates: each assertion follows the key into `attributes`, with no assertion removed |
| same | reader | `internal/component/bgp/plugins/gr/real_rib_test.go` line 181; `internal/component/bgp/reactor/reactor_readvertise_selected_test.go` line 769 (a sent row) | map index `community`; map index `next-hop` | migrates: each reads the key inside `attributes` |
| same | reader | the unit tests of the four changed packages (`internal/component/bgp/plugins/rib`, `internal/component/bgp/plugins/cmd/rib`, `internal/component/command`, `internal/component/lg`), 64 files in S1 | row fixtures and assertions on attribute keys | migrates in the phase that changes the writer; an assertion follows its key, none is removed |
| same | reader | stale readers of a route row: `check_gr_retention_bird_predicate.go` `zeGRRetentionReceivedRow`, `plugin_fixture_gr_retention.go` lines 279-282, `plugin_fixture_llgr_lifecycle.go` line 176, `gr/real_rib_test.go` line 169, `reactor/llgr_lifecycle_writer_test.go` line 370 | `stale` and `stale-level` at the top of a route row | preserved: both keys stay at the top of a route row |
| same | reader | decoders that read only keys that stay at the top: `check_srv6_resolvability.go` lines 41-54 (`peer`, `family`, `prefix`, `srv6-sid-resolvable`, `ineligible-reason`), `check_paths_limit_receive.go` lines 127-130 (`peer`, `direction`, `prefix`, `family`) | struct tags | preserved for the attribute keys, none of which they read; their `peer` tag migrates to `address` (D-5 rows) |
| same | reader | text matches over JSON: `check_extras.go` lines 228-233 (`contains` over `\| json compact`), `test/plugin/policy-statement-per-range-localpref.ci` lines 122-128, `test/plugin/policy-statement-composition-chain.ci` lines 154-160, `test/plugin/policy-statement-locrib-and-redistribute.ci` line 210, `test/plugin/bgp-pre-policy-received-routes.ci` line 112 | a substring or a regex over one attribute object | preserved: the attribute object keeps its bytes, and none of these matches reads depth or adjacency to a top-level key |
| same | reader | stage-script prefix checks: `test/reload/policy-statement-reload.ci` lines 59 and 65 (`has show bgp rib best => 10.0.0.0/24`) and the seven other `.ci` files of S3 with a `has ... show bgp rib` line | text match on a prefix | preserved: the prefix stays at the top and keeps its text |
| same | reader | `internal/test/fixture/ui_fixture_display_fill_filtered_command.go` lines 238-292, run by `test/ui/display-fill-filtered-command.ci` | header of `show bgp rib \| text`, of `\| display prefix \| text`, and of `\| display prefix \| fill alpha \| text`: the fill must bring back every bare column, `prefix` first and the rest in name order | preserved through AC-9 and AC-17: the bare table keeps its columns, and the fill orders the spread attribute columns with the row's own |
| same | reader | `test/plugin/rib-declared-order-refused.ci` line 106 (`show bgp rib \| limit peer 127.0.0.1 \| table`, contains a prefix) | text match on a prefix in a table | preserved: the prefix column stays |
| same | reader | a script or API client outside the repository that reads `\| json` | none in the tree | no migration: Ze is unreleased and the documentation pages state the row |
| best-row keys of `show bgp rib best` | writer | `rib_pipeline_best.go` `bestResultFor`, `bestResult` | `stale` and `stale-level` inside `attributes` | migrates: the two keys move to the top of the row; the attributes stay where they are |
| same | reader | `cmd/rib/rib.go` `registerRibAnswerShapes` | column order names `attributes` | migrates: the order names the attribute keys, and the command declares the nested record |
| same | reader | `internal/component/lg/handler_ui.go` `normalizeBestPathRows` | lifts `attributes` | preserved: the lift already exists and becomes the shared step |
| same | reader | `internal/test/fixture/plugin_fixture_15_show.go` line 456 and `register_show_rib_best_addpath.go` line 91 (read `next-hop` and `med` inside `attributes`), run by `test/plugin/lg-best-table.ci` and the show-rib-best scenarios | map index into `attributes` | preserved: the attributes stay where they are. No reader of a best row's stale mark was found, so the move of `stale` owes no reader conversion |
| same | reader | decoders of `best-path` that read only top-level keys: `check_best_route_transit_predicate.go` lines 38-41 and `check_rpki_reload.go` lines 203-204 (`prefix`, `best-peer`), `rpki_selected_revalidation.go` (`prefix`, `best-peer`), `plugin_fixture_06_fib.go` (`prefix`), `plugin_fixture_13_rib.go` line 648 (text contains of a prefix and a next-hop address) | struct tags, map index, text | preserved for `prefix` and the attributes, and a text match does not read depth; their `best-peer` reads migrate to `address` (D-5 rows) |
| same | reader | a script or API client outside the repository | none in the tree | no migration: Ze is unreleased |
| peer keys of route rows and best rows (D-5): `peer` (address) becomes `address`, `peer` (configured name) is added, `best-peer` becomes `address`, `multipath-peers` becomes `multipath-addresses` | writer | `rib_pipeline.go` `showRow` (through `rowKeyPeer`) and the session names of `rib_peer_name.go`; `rib_pipeline_best.go` `bestResult`, `bestResultFor`; `parseLimitPeerOperation`, which reads the same constant for the `limit` key | the address written under `peer`, `best-peer` and `multipath-peers`; no name written | migrates: the address under `address`, the name under `peer` (the empty string for a session with none), the siblings under `multipath-addresses`; the `limit` key keeps `peer` under its own constant |
| same | reader | `cmd/rib/rib.go` `registerPipeFilters` and `registerRibAnswerShapes`: the column orders naming `peer`, `best-peer` and `multipath-peers`, and the address fields `peer` and `best-peer` | declarations | migrates: the route orders name `peer` then `address`, the best order `family`, `prefix`, `peer`, `address`, `multipath-addresses`; the address field is `address` on all four commands. `multipath-addresses` is declared no address field, as `multipath-peers` is not, because the walk passes array elements by |
| same | reader | `internal/component/lg/handler_ui.go`, the `peer` read that fills `peer-address` in `normalizeRouteRows`'s loop and `bestPathPeerKey` (`best-peer`) in `normalizeBestPathRows` | map index | migrates: both read `address`; the birdwatcher and RFC 8522 keys the looking glass writes stay |
| same | reader | interop checkers decoding route or best rows: `check_srv6_resolvability.go` (`peer`, `best-peer`), `check_paths_limit_receive.go` line 127 (`peer`; its line 196 reads a Prometheus label and stays), `check_fib_depth.go` line 903, `check_gr_retention_bird_predicate.go` line 320, `check_llgr.go` line 311 (its line 375 decodes FRR's answer and stays), `check_rfc2545_neighbor_flip.go` line 393, `check_best_route_transit_predicate.go` line 40, `check_rpki_reload.go` line 204 | struct tags `peer`, `best-peer` | migrates: each reads `address`; an assertion keeps the value it compares |
| same | reader | fixtures decoding route or best rows: `pending_refusal_daemon_fixture.go` line 357, `plugin_fixture_13_rib.go` (lines 251-365 `best-peer`, line 681 `peer`), `plugin_fixture_16.go` line 615, `srv6_bestpath_fixture.go` line 69, `rfc4271_prospective_readers.go` line 41, `plugin_fixture_06_fib.go` and `plugin_fixture_10.go` (`best-peer`, `multipath-peers`), `plugin_fixture_15_show.go` line 451 (the best-row field list), `rfc4271_next_hop_daemon_fixture.go` line 308, `rfc8212_reload_observe.go` line 385, `rpki_selected_revalidation.go` line 179, `policy_final_alternate.go` line 82, `static_kernel_igp_cost_fixture.go` line 109, `sysrib_bgp_metrics_daemon_fixture.go` line 218; and `test/reload/bgp-rib-maximum-paths-reload.ci` line 171 (`has show bgp rib best => multipath-peers`) | struct tags, map index, text | migrates: each reads the new key, with no assertion removed. The other `peer` reads of those files decode events or peer rows and stay |
| same | reader (comments) | `test/plugin/multipath-basic.ci`, the scenario that runs `plugin_fixture_10.go`: its `PREVENTS` line, the description that ends "verifies multipath-peers", and the comment on the linger option, each naming `multipath-peers` | comment text | migrates: each comment names `multipath-addresses`, in the phase that renames the key |
| same | reader | the unit tests of the changed packages that build or assert a route or best row with `peer`, `best-peer` or `multipath-peers` (`cmd/rib/rib_shape_test.go`, the looking glass's `extract_routes_test.go`, `ribfake_test.go`, `handler_ui_test.go`, `handler_api_pagination_test.go`, `graph_trace_test.go`, the interop checkers' tests) | row fixtures | migrates in the phase that renames the key; each fixture is written in the producer's new shape |
| peer keys of the RIB's action answers (D-6): `peer` (address) becomes `address`, `peer` (configured name) is added | writer | `rib_commands.go` `injectRoute`, `withdrawRoute`, `refreshSelected`; `rib_replay.go` `refeedLocal` (both answers), each through `rowKeyPeer` | the address under `peer`; no name | migrates: the address under `address` with today's value, the configured name under `peer` (the empty string when none) |
| same | writer (declaration) | `internal/component/bgp/plugins/rib/yang/ze-rib-api.yang`, the `inject` and `withdraw` outputs | leaf `peer` of type `zt:ip-address` | migrates: leaf `address` (`zt:ip-address`, the description it has today) and leaf `peer` (a string: the configured name of the session at that address, empty when none) |
| same | reader | `rib_test.go` `TestInjectRoute_Basic` (`"peer":"10.0.0.1"` in the inject answer); `rib_next_hop_visibility_test.go` (`resp[rowKeyPeer]` and two whole-map assertions of the inject answer); `rib_refeed_local_test.go` (a whole-map assertion of the refeed-local answer naming `rowKeyPeer`) | text, map index, map equality | migrates: each assertion reads `address` with the value it compares today and `peer` with the name the test's session has (the empty string where it has none), none removed |
| same | reader | `rib_commands_test.go` (the withdraw test reads `existed`), `rib_refresh_selected_test.go` (reads `settled`), the other `refeed-local` assertions of `rib_refeed_local_test.go` (read `rebuilt`), `plugin_fixture_02.go` (text contains `"existed":true`), `test/plugin/rib-unresolved-next-hop-visibility.ci` (contains `"injected":"10.80.1.0/24"`) | map index, text | preserved: none reads the peer key, and a substring of another key keeps its bytes |
| same | reader | the senders of the hidden commands: `reactor_readvertise.go` `dispatchBoundFamilyCommand` (called by the readvertise pass and by `reactor_api_batch.go` for a prefix-restricted `refresh-selected`); the reactor tests' fake RIB answers (`rib_slot_refresh_test.go`, `reactor_readvertise_selected_test.go`, `{"settled": true}`) | status only | preserved: the sender discards the answer's data, and a fake answer holds no peer key |
| same | reader | a script or API client outside the repository that runs `request bgp rib inject` or `withdraw` | none in the tree | no migration: Ze is unreleased, and the `ze-rib-api` outputs state the two keys |

Not route rows, and out of scope: the decoders S2 found outside S1, and the
ones the census of 2026-12-07 had listed in error, read another daemon's or
another command's answer: `check_aigp_source_cost.go` (the receipt of
`request interop aigp-cost`), `check_policy_final.go`,
`check_drain_predicate.go`, `check_export_policy_reload_predicate.go` and
`check_rfc4271_partial_bit.go` (FRR's JSON), `check_flowspec_gobgp_predicate.go`
(GoBGP's JSON), `check_med_pmacct_epoch.go` (BMP), `plugin_fixture_06_fib.go`
`fixture06AllNextHops` (the system RIB), `rpki_selected_revalidation.go` line
266 (`show rib`), and the `Attributes` hex of `rfc8212_reload_observe.go`,
`register_rfc9774_as_set_accept.go` and `policy_final_alternate.go` (BGP
events).

### Integration Points
- The declaration registry of `internal/component/command` - one more declaration kind, carried on the table style and read by the column selection, the column sequence and the table and text renderers.
- `registerPipeFilters` and `registerRibAnswerShapes` - the four route commands declare `attributes`.
- `extractRoutes` of the looking glass - one lift for both row kinds.

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The three answers of the Task table are what `show bgp rib best` gives today | derived from `selectRecord`; no daemon was run | the wiring `.ci` is written first and run against the unchanged tree: it must show the refusal and the cut | unvalidated |
| A-2 | Every render entry builds its style through `tableStyleForCommand` or `tableStyleForWords`, so a declaration on the style reaches all of them | read on 2026-12-08: the seven construction sites are `processPipesChecked`, `processStreamPipes`, `RenderRecords`, the counted-document plan, the two stream-line sites and the dispatch line; `applyDisplaySelect` and `recordsSelected` receive only the `columnRequest`, and `applyPipesRecords` builds no style | `TestNestedRecordReachesEveryRenderEntry` runs one row set through each entry and compares the selection and the columns; a new entry that builds its style another way fails it | validated by reading, test owed |
| A-3 | No route row writes a top-level key that is also an attribute key | the row writers and the attribute writers read on 2026-12-07 share no key | `TestRouteRowKeysDoNotCollideWithAttributes` over received, sent, local and best rows | unvalidated |
| A-4 | Route rows and best rows cross as self-describing items, so the positional branch of `recordsSelected` is not reached by these commands | the RIB plugin sets no head schema on these answers (no `Fields` in its row writers, read on 2026-12-08) | AC-18 holds the positional branch to today's behavior; a positional answer naming a nested field is refused by `displayNoFieldError`, never cut in silence | unvalidated |
| R-1 | A reader of a flat attribute key is missed and reads nothing in silence | a looking-glass page shows a route with no next hop; an interop checker times out waiting for a value | the census rows above, derived from three searches with no cut-off, the scoped functional runs, and `TestExtractRoutesLiftsNestedAttributes` | open |
| R-2 | The nested-record rule changes `display` or `fill` on a command that did not ask for it | a test of `pipe_columns_test.go` or `pipe_table_test.go` goes red | the rule applies only where a command declares a nested record; `TestDisplayUndeclaredNestedRecordKeepsTieRefusal` holds today's refusal | open |
| R-3 | A row field and an attribute share a name on a later row kind | the table shows one column where the JSON holds two values | the renderer prints both, the nested one headed by the container and the name; A-3 keeps the RIB rows free of it | open |
| R-4 | The row grows and the per-row allocation of a million-route walk rises | `bestRowWriter` reuses one buffer; a route row is a map marshaled per row | the route row gains one map per row; the implementation measures `./le perf` on the route walk before and after and reports the figure | open |
| R-5 | A sibling spec edits the same declarations | `spec-show-bgp-one-name-for-the-peer-address` converts the peer rows and leaves the route rows to this spec, which gives them the same keys (D-5); `spec-show-bgp-operators-over-identity-keyed-rows` owns identity keys | this spec changes the RIB's route rows, best rows and four action answers (D-5, D-6, AC-21); that sibling converts the peer rows and the BGP peer command package's action answers (its D-2) and names the RIB's four answers as this spec's work (its D-4); both write `peer` as the empty string for a peer with no name | open |
| A-6 | `inject` and `withdraw` name at most one configured peer for an address | config refuses two peers with one remote IP (`checkDuplicateRemoteIPs`); a peer removed from config keeps its owner in `peerMeta` only until `forgetPeerSourceLocked`, which deletes its name too, but a retained owner and a new owner at one address under two names was not traced | `TestRIBActionAnswersNameAddressAndPeer` covers a named session, an address with no session, and two owners at one address; the implementation names the owner whose session is up (`peerUp`) when the owners at the address disagree, and writes the empty string when none or both of them are up: one name, or none, never a guess between two | unvalidated |
| A-5 | The row writers can read each session's configured name as they write a row | `recordPeerName` keeps it by owner under `peerMu`; how a `RouteItem` reaches its owner in every walk (streamed, bounded, best, protocol) was not traced | `TestRouteRowsNamePeerByAddressAndName` over a named and an unnamed session, on each walk; if a walk cannot reach the owner, the name travels on the item where the walk builds it, never through a second record | unvalidated |
| R-6 | `spec-cli-pipe-column-modifiers` renames `\| display` to `\| select` and adds `\| where`, `\| hide`, `\| sort` and the depth-limited renderer without reading the nested-record declaration, so `\| where next-hop = ...` finds nothing and the depth limit summarizes `attributes` as one cell | that spec does not name the declaration today | the declaration is documented in `docs/architecture/api/commands.md`, "Per-command declarations", and in `docs/architecture/cli/output-and-pipes.md`, "How to structure a command payload so pipes work", in the phase that adds it, so that spec's design reads it; the main session is told the spec needs that line | open |
| R-7 | A best table gains attribute columns before the width fitting exists, and wraps on a narrow terminal | `show bgp rib best \| table` today prints five columns with one sub-table cell | the best table gains the columns `show bgp rib \| table` already prints at the same width; the width fitting of `spec-cli-pipe-column-modifiers` covers both | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show bgp rib \| display prefix next-hop \| json` through `ze cli -c` | → | `showRow`, then the display selection over a declared nested record | `test/plugin/show-bgp-rib-nested-attributes.ci` |
| `show bgp rib best \| display family prefix next-hop \| json` through `ze cli -c` | → | `bestResultFor`, then the same selection | `test/plugin/show-bgp-rib-nested-attributes.ci` |
| `show bgp rib \| table` and `show bgp rib best \| table` through `ze cli -c` | → | the table renderer over a declared nested record | `test/plugin/show-bgp-rib-nested-attributes.ci` |
| `show bgp rib \| json` and `show bgp rib best \| json` through `ze cli -c`, against a session configured with a name | → | `showRow` and `bestResultFor` naming the peer by `address` and `peer` (D-5) | `test/plugin/show-bgp-rib-nested-attributes.ci` |
| `show bgp rib best \| display prefix \| fill alpha \| text` through `ze cli -c` | → | the column sequence over the spread key set | `test/plugin/show-bgp-rib-nested-attributes.ci` |
| `request bgp rib inject 192.0.2.1 ipv4/unicast 10.9.0.0/24 \| json` and `request bgp rib withdraw 192.0.2.1 ipv4/unicast 10.9.0.0/24 \| json` through `ze cli -c`, against the session configured with a name | → | `injectRoute`, `withdrawRoute` naming the peer by `address` and `peer` (D-6) | `test/plugin/show-bgp-rib-nested-attributes.ci` |
| `show bgp rib \| display prefix \| fill alpha \| text` through `ze cli -c` | → | the same, on the route row | `test/ui/display-fill-filtered-command.ci` (existing, unchanged) |
| the looking-glass route table and `GET /api/looking-glass/routes/...` | → | `extractRoutes` | `test/plugin/lg-received-sent.ci`, `test/plugin/lg-best-table.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show bgp rib \| json` with a received route `10.0.0.0/24` from `192.0.2.1`, next hop `192.0.2.1`, AS path `65001` | the row holds `address` `192.0.2.1`, `direction`, `family`, `prefix` at the top and an object `attributes` holding `next-hop` `192.0.2.1`, `as-path` and `origin`; no attribute key is at the top | `best`, `age`, `path-id`, `add-path`, the resolvability keys and the `origin-*` keys stay at the top: each describes the route in the RIB and none is a path attribute |
| AC-2 | `show bgp rib \| advertised \| json` with a sent route | the row holds its attributes under `attributes`, `next-hop` included | `raw-nlri` and `path-id` stay at the top for the same reason |
| AC-3 | `show bgp rib best \| json` for the same prefix | the row holds `family`, `prefix`, `address` at the top and `attributes` holding the same keys and values the route row of AC-1 holds | `multipath-addresses` sits at the top and is absent when no path ties, as `multipath-peers` is today |
| AC-4 | a stale route, in `show bgp rib \| json` and in `show bgp rib best \| json` | both rows hold `stale` true and `stale-level` at the top, and neither holds them inside `attributes` | none: the stale mark is the RIB's state for the route, and one place is the point of the change |
| AC-5 | `display prefix next-hop \| json` after `show bgp rib` and after `show bgp rib best` | both answer rows holding `prefix` at the top and `attributes` holding `next-hop` alone | the envelope key and the row count stay; no other key survives the selection |
| AC-6 | `display family prefix next-hop` and `display next-hop origin` after `show bgp rib best` | the first answers all three fields and the second answers `attributes` holding the two | none: a requested field the row or its nested record holds is never cut |
| AC-7 | `display attributes next-hop` after either command | answers `attributes` narrowed to `next-hop`, as it does today on a best row | the explicit container form stays: an operator and a saved alias may hold it |
| AC-8 | `display uptime` after `show bgp`, every chain of `TestDisplayAmbiguityFixRunsAndSelects`, and every `fill` chain of the existing `pipe_table` tests | each answers, orders or refuses exactly as before this work | every existing refusal and order stays: those commands declare no nested record |
| AC-9 | `show bgp rib \| table` | the header holds `peer`, `address`, `direction`, `family`, `prefix`, `next-hop`, `path-id`, `as-path`, `origin`, `local-preference`, `med`, `community` in that order, each attribute cell showing its value, and no `attributes` column | a key no order names still prints after the declared ones, as `RegisterColumns` states |
| AC-10 | `show bgp rib best \| table` | the header holds `family`, `prefix`, `peer`, `address`, `multipath-addresses`, then one column for each attribute, and no cell holds a sub-table of attributes | none |
| AC-11 | `display prefix next-hop \| table` after either command | a table of two columns, `prefix` and `next-hop` | none |
| AC-12 | `\| resolve \| json` after either command | `address-name` sits beside `address` at the top of both rows, and `next-hop-name` sits beside `next-hop` inside `attributes`; no row gains `peer-name` or `best-peer-name` | nothing else is decorated: `prefix`, `peer` (a name) and `multipath-addresses` are in no address-field list |
| AC-13 | the RIB's own operations `limit peer`, `prefix`, `path`, `community`, `family` and `match`, after `show bgp rib` | each keeps the routes it kept before the change | none of them reads a key's depth; a `match` on text an attribute shows still finds the row |
| AC-14 | the looking-glass route table, route detail, the three graphs, `GET /api/looking-glass/routes/...` and the RFC 8522 answer, over received, sent and best routes | each shows the next hop, AS path, origin, local preference, MED and communities of every route, as before | the birdwatcher and RFC 8522 keys stay as they are: that contract is normative |
| AC-15 | one row set of a command that declares a nested record, rendered through each of the seven entries that build a table style (`processPipesChecked`, `processStreamPipes`, `RenderRecords`, the counted-document plan, both stream-line sites, the dispatch line), with the same `display`, `fill` and format | every entry gives the same selected fields and the same column sequence, and both selection functions (`applyDisplaySelect`, `recordsSelected`) find the nested field | none: an entry that misses the declaration would answer a different table for the same chain |
| AC-16 | every row writer of the RIB plugin, over a received, a sent, a local and a best route | the set of top-level keys and the set of keys under `attributes` share no name | none: a shared name would make one column stand for two values |
| AC-17 | `display prefix \| fill alpha \| text`, `display prefix \| fill \| text` and `display prefix \| fill alpha reverse \| text`, after `show bgp rib` and after `show bgp rib best` | each header leads with `prefix`; the rest holds every column of the bare `\| text` of that command, the attribute columns included and no `attributes` column, ordered by name for `alpha`, by the command's declared order for a bare `fill`, and reversed for `reverse`; the count equals the bare table's | none: a fill that dropped or boxed the nested fields would hide attributes the bare table shows |
| AC-18 | a command that declares a nested record and answers positional rows with a head schema, given `display` naming a field of the nested record | the chain is refused with today's no-field message, naming the field; no row is cut in silence | the positional branch keeps today's selection: no route command answers positionally, and A-4 records it |
| AC-19 | `show bgp rib \| json` and `show bgp rib best \| json`, with a route from a session configured with the name `edge1` at `192.0.2.1` and a route from a session with no name at `192.0.2.2` | the first route's row and its best row hold `"address": "192.0.2.1"` and `"peer": "edge1"`; the second holds `"address": "192.0.2.2"` and `"peer": ""`; a tied best path lists its siblings' addresses under `multipath-addresses`; no row holds a key `best-peer` or `multipath-peers`, and no `peer` holds an IP address | a locally originated route carries under `address` what it carries under `peer` today, and under `peer` its source's configured name, the empty string when it has none. A row without the key `peer` is not permitted: the 2026-11-24 row forbids one fact without the other |
| AC-20 | `show bgp rib \| limit peer edge1` and `\| limit peer 192.0.2.1`, after `show bgp rib` and `show bgp rib best`; and the RIB metrics | each `limit` selects the same routes as before the change, and `limit address ...` is refused by the same message that refuses any key but `peer`; the metric series keep their `peer` label | none |
| AC-21 | each RIB action answer that names a peer, for a session `edge1` at `192.0.2.1`: `request bgp rib inject` and `request bgp rib withdraw` given `192.0.2.1`, `request bgp rib refresh-selected`, and `request bgp rib refeed-local` with no direct row and with a row rebuilt; and `inject` and `withdraw` given `198.51.100.7`, an address no session holds | each answer for `edge1` holds `"address": "192.0.2.1"` (for `inject` and `withdraw`, the argument as given, the value `peer` holds today) and `"peer": "edge1"`, beside its other keys unchanged; the answers for `198.51.100.7` hold that address under `address` and `"peer": ""`; no answer holds an address under `peer`; the `ze-rib-api` outputs of `inject` and `withdraw` declare `address` (an IP address) and `peer` (the configured name) | `injected`, `withdrawn`, `existed`, `family`, `owner`, `session`, `settled` and `rebuilt` stay: none names the peer. The route is still filed under the address, never under the name (D-6) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRouteRowNestsPathAttributes` (RIB plugin package) | AC-1, AC-2: red today, the attributes are at the top | |
| `TestBestAndRouteRowsCarryTheSameAttributes` | AC-3 | |
| `TestStaleMarkSitsAtTheTopOfBothRows` | AC-4: red today on the best row | |
| `TestRouteRowKeysDoNotCollideWithAttributes` | AC-16 | |
| `TestRibOperationsSelectTheSameRoutes` | AC-13, AC-20 | |
| `TestRouteRowsNamePeerByAddressAndName` | AC-19, A-5: red today, the address is under `peer` and no name is written; over the streamed, bounded, protocol and best walks | |
| `TestRIBActionAnswersNameAddressAndPeer` (RIB plugin package) | AC-21, A-6: one answer from each of `injectRoute`, `withdrawRoute`, `refreshSelected` and both answers of `refeedLocal`, for a session named `edge1`, each holding `address` with the value `peer` holds today and `peer` `edge1`; `inject` and `withdraw` for an address no session holds answer `peer` as the empty string; two owners at one address under two names answer the name of the one that is up; red today, the address is under `peer` and no name is written | |
| `TestRIBAPIOutputsDeclareAddressAndPeer` (RIB YANG package) | AC-21: the `inject` and `withdraw` outputs of `ze-rib-api` hold a leaf `address` of type `ip-address` and a leaf `peer` of type string; red today, `peer` is the `ip-address` leaf | |
| `TestDisplaySelectsFieldOfDeclaredNestedRecord` (command package) | AC-5, AC-6: red today, refused or cut | |
| `TestDisplayExplicitContainerStillNarrows` | AC-7 | |
| `TestDisplayUndeclaredNestedRecordKeepsTieRefusal` | AC-8 | |
| `TestTableSpreadsDeclaredNestedRecord` | AC-9, AC-10, AC-11: red today on a best row | |
| `TestFillOrdersSpreadNestedColumns` | AC-17: `alpha`, the bare fill and `reverse` over a row with a declared nested record; red today, the fill sees one `attributes` key | |
| `TestNestedRecordReachesEveryRenderEntry` | AC-15: the seven entries and both selection functions | |
| `TestPositionalAnswerRefusesNestedField` | AC-18 | |
| `TestResolveDecoratesAddressInNestedRecord` | AC-12 | |
| `TestRouteCommandsDeclareAttributesNestedRecord` (RIB command package) | AC-9, AC-10: the four route commands declare it, and the best column order names the attribute keys | |
| `TestExtractRoutesLiftsNestedAttributes` (looking glass package) | AC-14: red once the row nests, until the lift is shared | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-bgp-rib-nested-attributes` | `test/plugin/show-bgp-rib-nested-attributes.ci` | an operator types the same `display` and `fill` chains after `show bgp rib` and `show bgp rib best`, reads the next hop in both, and reads the same columns under `\| table` | | <!-- doc-links: ignore (file this spec plans and has not created yet) -->
| `display-fill-filtered-command` | `test/ui/display-fill-filtered-command.ci` | existing scenario, unchanged: the fill after `show bgp rib` still brings back every bare column in name order | |
| `lg-received-sent`, `lg-best-table`, `dispatch-pipe-chain-applied`, `mcp-pipe-chain-applied`, `policy-statement-reload` and the other scenarios of the census | `test/plugin/`, `test/ui/`, `test/reload/` | existing scenarios; a reader the census marks "migrates" is converted to the nested keys with no assertion removed, and a "preserved" one runs unchanged | |
| the interop scenarios whose checkers decode a route row | `internal/le/interoplab/bgp` | existing scenarios; each converted checker is run against its scenario by the main thread | |

## Subsystems changed
- `internal/component/bgp/plugins/rib` - the route row nests its path attributes; the stale marks sit at the top of both row kinds; both rows name the peer by `address` and `peer`, the best row its siblings by `multipath-addresses`; the `limit` key keeps `peer` under its own constant; the four action answers that name a peer write `address` and `peer` (D-6, AC-21), naming the session by owner or by address
- `internal/component/bgp/plugins/rib/yang` - the `ze-rib-api` outputs of `inject` and `withdraw` declare `address` (the IP, as `peer` did) and `peer` (the configured name)
- `internal/component/bgp/plugins/cmd/rib` - the four route commands declare `attributes` as the nested record of their row; the column orders name `peer` and `address` and the best order the attribute keys; the address field is `address`
- `internal/component/command` - the nested-record declaration on the table style, the column selection over it on the bounded and record paths, the column sequence over the spread key set, and the table and text columns from it
- `internal/component/lg` - both row kinds take one lift of `attributes`, and the peer's address is read from `address`

The test readers (interop checkers, fixtures, `.ci` scenarios, unit tests in other packages) are in the census and follow in the phase that changes the writer.

### Integration Checklist
- [ ] YANG: Yes, two output leaves of `ze-rib-api` (`inject` and `withdraw`: `address` and `peer`, D-6); no config leaf and no command path changes, so `./le yang glue check` and `./le doc yang-contract command-contract` are owed. CLI grammar: N-A, no token changes. Pipe completeness: Yes, the nested-record declaration of the four route commands, read by `display`, `fill`, `table` and `text`. Doctor check: N-A, no new problem class. Plugin declarations: N-A, the Stage 1 declaration is not changed. Discovery: `docs/architecture/api/commands.md`, "Per-command declarations", and `docs/architecture/cli/output-and-pipes.md`, "How to structure a command payload so pipes work" (its "Declare metadata once" rule), gain the declaration, which is where `ai/INDEX.md` and `ai/doors/commands-cli.md` send a reader of command answers

### Documentation Update Checklist
- [ ] `docs/architecture/api/commands.md` ("RIB Commands", "`| display` and `| fill`", "Per-command declarations"), `docs/architecture/cli/output-and-pipes.md` ("How to structure a command payload so pipes work"), `docs/guide/command-reference.md`, and the seven pages the census key search found showing a route command beside an attribute key (`docs/guide/monitoring.md`, `docs/functional-tests.md`, `docs/guide/mcp/overview.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/ipc_protocol.md`, `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`): each is checked, and an example or key table that shows a route row or a best row follows the nested row and the peer keys of D-5, in the phase that changes the writer. The pages that name `best-peer`, `multipath-peers` or a route row's `peer` are found by the same key search. `docs/architecture/api/birdwatcher-compat.md`, "9. Testing": the sentence "the plugin answers under `best-path`, each row naming its winner in `best-peer` and nesting its attributes under `attributes`" becomes "the plugin answers under `best-path`, each row naming its winner's address in `address` and its configured name in `peer`, and nesting its attributes under `attributes`", in the Rows phase; the birdwatcher keys the looking glass writes do not change. The `ze-rib-api` descriptions of the `inject` and `withdraw` outputs state the two keys (they are the published contract of those answers; a search of `docs` found no page that shows either answer's keys), and `docs/guide/route-injection.md` is checked for a sentence on what `inject` answers, in the Rows phase. `./le spec citation anchors spec plan/release/fixes/spec-show-bgp-rib-best-row-top-level-fields.md` lists the anchored claims

## Design presentation

### What changes
- A route row of `show bgp rib`, `show bgp peer rib` and `show bgp rib protocol` carries its path attributes under `attributes`, as a best row does.
- `stale` and `stale-level` sit at the top of both row kinds.
- A command can declare that a key of its row holds a nested record of that row. `display` then finds a field in the row or in that record, `fill` orders that record's fields with the row's own, and `| table` and `| text` print them as columns. Every entry that renders an answer reads the declaration. The four route commands declare `attributes`.
- Both row kinds name the peer as a peer row does: `address` for its IP address, `peer` for the session's configured name. `best-peer` and `multipath-peers` give way to `address` and `multipath-addresses` (D-5). A session with no name answers `peer` as the empty string, as a peer row does.
- The RIB's four action answers that name a peer (`request bgp rib inject`, `withdraw`, `refresh-selected`, `refeed-local`) name it the same way, and the `ze-rib-api` outputs of `inject` and `withdraw` declare both keys (D-6).
- The looking glass, the interop checkers, the fixtures, the scenarios and the pages follow in the same work. No flat copy of an attribute, and no second key for the peer, is kept.

### Before and after
- **Before, `show bgp rib | json`:** a row holds `"peer": "192.0.2.1", "prefix": "10.0.0.0/24", "next-hop": "192.0.2.1", "origin": {...}, "as-path": {...}`.
- **After:** the row holds `"peer": "edge1", "address": "192.0.2.1", "prefix": "10.0.0.0/24", "attributes": {"next-hop": "192.0.2.1", "origin": {...}, "as-path": {...}}`. A best row holds `"prefix": "10.0.0.0/24", "best-peer": "192.0.2.1", "attributes": {...}` before, and `"prefix": "10.0.0.0/24", "peer": "edge1", "address": "192.0.2.1", "attributes": {...}` after, the attributes the same.
- **Before, `show bgp rib best | display family prefix next-hop`:** rows of `family` and `prefix`, and no next hop. `display prefix next-hop` is refused and names `display attributes next-hop prefix`.
- **After:** both chains answer every field asked for, after `show bgp rib best` and after `show bgp rib`.
- **Table:** `show bgp rib | table` prints the same eleven columns before and after. `show bgp rib best | table` prints one cell holding a sub-table of attributes today, and one column for each attribute after.
- **Fill:** `show bgp rib best | display prefix | fill alpha | text` prints today `prefix`, then `attributes` (a sub-table), `best-peer`, `family`, `multipath-peers`. After, it prints `prefix`, then `address`, `as-path`, `community`, `family`, `local-preference`, `med`, `multipath-addresses`, `next-hop`, `origin`, `peer` and the other columns of the bare table, by name.
- **An action answer:** `request bgp rib withdraw 192.0.2.1 ipv4/unicast 10.0.0.0/24`, with a session `edge1` at `192.0.2.1`, answers `"withdrawn": "10.0.0.0/24", "peer": "192.0.2.1", "family": "ipv4/unicast", "existed": true` before, and `"withdrawn": "10.0.0.0/24", "address": "192.0.2.1", "peer": "edge1", "family": "ipv4/unicast", "existed": true` after.
- **A stale best path:** `"attributes": {"stale": true, "stale-level": 1, ...}` today, `"stale": true, "stale-level": 1, "attributes": {...}` after.

### Alternatives set aside
- **Flatten the best row and leave `show bgp rib` as it is.** One writer changes, no pipe mechanism is added, and the readers of `show bgp rib` do not move. It gives one row shape as well. Set aside because the decision of 2026-11-24 chose the nested shape, to separate the route's RIB facts from its path attributes, and the 2026-12-07 row asks for a logically nested tree.
- **A rule with no declaration: any single nested object belongs to its row.** No command would declare anything. Set aside because it changes `display`, `fill` and the table of every command that answers a nested object, where a sub-table in a cell and a tie refusal are today's documented answers.
- **Leave `display` alone and document `display attributes next-hop`, or `| get attributes` once it exists.** The operator still types one chain for the top of the row and another for the attributes, `| get` drops the prefix that says which route a row is, and the table of `show bgp rib` loses its attribute columns to one cell.
- **Wait for `spec-cli-pipe-column-modifiers` and build the lookup into `| select`.** That spec is post-release, and the release fix is the uniform row; the declaration added here is what `| select` reads when the rename lands, so no work is done twice.
- **Leave the route rows' peer keys as they are, or rename only the address.** Leaving them keeps `peer` an address on the route views while it is a name on the peer views, which "One vocabulary per subject" and the 2026-11-24 row exclude (D-5). Renaming only the address, with no name, is smaller, but a route table would then name the peer of a route only by its address, where every peer view names it by both; the RIB already holds the name (`recordPeerName`), so carrying it costs one lookup per row.
- **Keep the action answers' `peer` as the address (this spec's text until 2026-12-08).** Smaller, and no YANG leaf changes. Set aside because `peer` would then hold an address in four RIB answers and a name in every other answer of the tree, the one key with two meanings the 2026-11-24 row's record excludes, and a script that reads `peer` from a withdrawal would read `192.0.2.1` where `show bgp health` answers `edge1` (D-6).
- **Leave `peer` out of a row or an answer whose session has no name.** One less key on a dynamic peer's rows. Set aside because the 2026-11-24 row forbids a row carrying one of the two facts without the other, and an answer would then hold two row shapes; `spec-show-bgp-one-name-for-the-peer-address` writes the empty string, and both specs keep one convention.
- **Keep the flat keys beside `attributes` for a time.** Two places for one fact, and `ai/rules/cli.md` forbids a kept second spelling before the first release.

### Documents departed from
none

### Choices for Thomas
None.

Decided and removed from this list on 2026-12-08:
- **`peer` and `address` on route rows.** Decided as D-5 (Task) and designed here: a route row and a best row hold the peer's IP address under `address` and the configured name under `peer`, and `multipath-peers` becomes `multipath-addresses`. The earlier reading, that the peer-row ruling and "One vocabulary per subject" left it open, missed the rule's own words, "Never rename `address` to `peer`", the 2026-11-24 row's meaning of `peer` now recorded on `docs/architecture/api/commands.md`, and the `address` that `spec-show-bgp-operators-over-identity-keyed-rows` gives the Adj-RIB-In rows of the same subject.
- **The RIB's action answers.** Decided as D-6 (Task) by the main session, by the reading D-5 uses and as `spec-show-bgp-one-name-for-the-peer-address` decides them (its D-4): `request bgp rib inject`, `withdraw`, `refresh-selected` and `refeed-local` answer the IP under `address` and the configured name under `peer`, so `request bgp rib withdraw 192.0.2.1 ipv4/unicast 10.0.0.0/24` answers `"address": "192.0.2.1", "peer": "edge1"`. The earlier AC-21, which kept them out, was this spec's own scope line and no ruling; it is replaced.
- **A session with no configured name.** Aligned with `spec-show-bgp-one-name-for-the-peer-address` (its AC-8): `peer` is the empty string, never left out, because the 2026-11-24 row forbids one of the two facts without the other.
- **The operator `where`.** Decided by the 2026-12-07 row of `docs/architecture/api/commands.md`: `where` is part of the standard pipe set, built by `spec-cli-pipe-column-modifiers`. This spec adds the declaration it reads and builds no operator.
- **The pre-policy received view.** Left unchanged here: its rows hold the IP under `peer`, the name under `peer-name`, and five attributes both at the top and under `attributes` (`prePolicyViewPath.row`). `spec-show-bgp-structured-tree` folds `show bgp adj-rib-in pre-policy` into `show bgp rib \| pre-policy`, and its "Keyed answers and the row-key declaration" (the `show bgp adj-rib-in pre-policy` row, amended 2026-12-08) and AC-K6 give those rows the IP under `address`, the configured name under `peer`, and the attributes under `attributes` once, retiring `peer-name`, by "One vocabulary per subject" (`docs/architecture/cli/output-and-pipes.md`). That spec owns the alignment.
- **Where the decision of 2026-11-24 is recorded.** Not a design choice: it is a row of `docs/architecture/api/commands.md` (`9dd069326e`), cited at the head of this spec and in `## Design documents`.

## Implementation Steps

1. **Phase: Wiring** -- write `show-bgp-rib-nested-attributes.ci` outside `test/` first (`/ze-test`) and run it against the unchanged tree to settle A-1. Write the unit tests of the test plan and see each one red for the reason its row states.
2. **Phase: Pipe layer** -- add the nested-record declaration to the command package and carry it on the table style from both constructors; hand it to both selection functions; spread the nested fields into the key set before `orderKeys`, so display, fill and the declared order judge them; render them as columns. No command declares it yet, so no answer changes. Update "Per-command declarations" and "`| display` and `| fill`" of `docs/architecture/api/commands.md`, and "How to structure a command payload so pipes work" of `docs/architecture/cli/output-and-pipes.md`.
3. **Phase: Rows** -- nest the attributes of the route row, move the stale marks to the top of both rows, name the peer by `address` and `peer` on both rows and the siblings by `multipath-addresses` (D-5), split `rowKeyPeer` so the `limit` key keeps `peer` under a constant of its own (AC-20), give the four action answers `address` and `peer` and change the two `ze-rib-api` output leaves (D-6, AC-21), declare `attributes` for the four route commands, and name the new keys in the column orders and the address fields. In the same phase: share the lift in the looking glass, and convert each reader the census marks "migrates" and the pages that show a row.
4. **Phase: Prove** -- the scoped package tests under `ze_bgp`, the named `.ci` scenarios, `./le doc check all`, the route-walk figure of R-4 and the changed-code lint of the four packages, run by the main thread.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-08 |
| Checked at | 0317700858 |
| Verdict | REWORK, done in this revision |
| Evidence | `selectRecord` in `internal/component/command/pipe_columns.go` no longer drops an unnamed container: it picks the record with the most requested fields and refuses an equal match |
| Evidence | `bestResultFor` and `serializeRouteItem` still place the attributes at two depths, so the defect is live |
| Evidence | `pipeCatalog` holds no `where`, `select`, `hide` or `get`; the 2026-12-07 row of `docs/architecture/api/commands.md` decides them and `spec-cli-pipe-column-modifiers` builds them |
| Evidence | the architecture page for pipes that the skeleton cited under the `cli` folder did not exist then; `docs/architecture/cli/output-and-pipes.md` was added on 2026-12-07 by dc66a691f1 and is cited here |
| Evidence | the skeleton listed files to modify; they are replaced by `## Subsystems changed` |
| Evidence | `9dd069326e` recorded the 2026-11-24 rulings as rows of `docs/architecture/api/commands.md`; read with "One vocabulary per subject", the `peer` and `address` row settles the one choice this spec had left for Thomas, designed as D-5 |

The goal holds: one route is still described two ways. The skeleton's symptom
was stale. It said `display prefix next-hop` answers a prefix and nothing
else. The selection was rewritten since, and the chain is now refused, while a
chain that names more row fields than attribute fields still loses the
attributes in silence. The Task states the three outcomes as derived from the
code. The owner decision of 2026-11-24 stands and is designed here as
recorded; the rulings of 2026-12-07 keep its direction and move the operators
it named into `spec-cli-pipe-column-modifiers`. The revision of 2026-12-08
answers the judge's refusal of 2026-12-07: the census is derived from three
searches with no cut-off, `| fill` is designed and tested, every render entry
is named, and the records the design rests on are cited. Overturning evidence:
a run of the wiring scenario against the unchanged tree that answers the next
hop for all three chains.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/bgp/plugins/rib/`, the same for `internal/component/bgp/plugins/cmd/rib/`, `internal/component/command/` and `internal/component/lg/`, `./le test functional plugin`, `./le test functional ui`, `./le test functional reload`, and `./le go lint run scope` for each of the four packages
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove <spec-path>`)
