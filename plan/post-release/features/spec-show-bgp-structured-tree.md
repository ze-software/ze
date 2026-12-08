# Spec: show-bgp-structured-tree

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Post-release command-surface rationalization applying the 2026-12-07 structured-tree and pipe model to `show bgp*` (depends on Stage 2 pipe engine). |
| Scope | cli |
| Depends | `plan/post-release/features/spec-cli-pipe-column-modifiers.md`; `plan/release/fixes/spec-show-bgp-operators-over-identity-keyed-rows.md` (the row-key declaration this spec deletes) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Rationalize all 35 live `show bgp*` commands onto Thomas's 2026-12-07
structured-tree and Nushell-inspired pipe model
(`docs/architecture/cli/output-and-pipes.md`,
`plan/records/ruling-cli-structured-tree-and-pipes.md`).

This spec coordinates with three existing design specs in `plan/release/fixes/`:
- `spec-show-bgp-one-name-for-the-peer-address.md` (`peer` = name, `address` = IP)
- `spec-show-bgp-rib-best-row-top-level-fields.md` (uniform `attributes` nesting on RIB rows)
- `spec-show-bgp-operators-over-identity-keyed-rows.md` (decorates the shipped keyed maps for the release and adds the row-key declaration; this spec converts those maps to lists of rows and deletes that declaration, as "Keyed answers and the row-key declaration" below states)

Note: removing `show bgp peer` and folding `show bgp family <afi> <safi>` into
`show bgp | limit family <afi/safi>` will require explicit `departs` rows in
`## Design documents` against the 2026-12-06 `show bgp peer` decision row in
`docs/architecture/api/commands.md` and the 2026-12-01 `ruling-bgp-family-keyword.md`
record during the design phase.

Note (amended 2026-12-08): turning the keyed maps into lists of rows also
departs from the 2026-11-24 row of `docs/architecture/api/commands.md` on the
decoration shape over identity-keyed maps ("Keep the raw IP address as the map
key"), which the release fix builds on. The design phase presents that
departure with the other two, before and after, quoting the row's Decision cell
whole.

### Target `show bgp*` Layout

1. **`show bgp` (absorbs `show bgp peer`, `show bgp peer history`, `show bgp peer rib`, `show bgp health`, and optionally `show bgp family`):**
   - Single rich speaker-and-peers tree: router totals (including
     `peers-not-established`) beside `peers[]` list (never an IP-keyed map),
     where each peer nests `capabilities`, `statistics`, `timers`, `messages`,
     `session-facts`, and lazy `history`.
   - Default bare `show bgp` prints the clean router totals and screen-fitting
     peer table with nested sub-objects summarized.
   - Standard pipes: `| status`, `| summary`, `| peers`, `| limit peer <sel>`,
     `| limit family <afi/safi>`, `| get capabilities` / `| capabilities`,
     `| get statistics` / `| statistics`, `| get history` / `| history`,
     `| get session-facts` / `| session-facts`, `| depth <n>`, `| recursive`.
   - Retire `show bgp peer`, `show bgp peer history`, `show bgp peer rib`, and
     `show bgp health`.
2. **`show bgp rpki` (collapses all 6 RPKI commands into 1 rich lazy tree):**
   - Owns validation/ASPA settings, session/VRP/ASPA totals, `cache-servers[]`
     (full RTR protocol fields, summarized at depth 1), lazy `roas[]`, and lazy
     `aspas[]`.
   - Bare `show bgp rpki` prints counters, summarized `cache-servers`, and
     lazy counts for `roas` and `aspas` without serializing 500k ROAs.
   - Pipes: `| status`, `| summary`, `| get cache-servers` / `| cache`,
     `| get roas` / `| roas` with `| limit prefix <pfx>` and `| limit asn <asn>`,
     `| get aspas` / `| aspas` with `| limit asn <asn>`.
   - Retire `show bgp rpki status`, `summary`, `cache`, `roa`, and `aspa`.
3. **`show bgp rib` (unifies RIB narrowing and views):**
   - Move all single-key filters under `| limit <key> <value>` (`peer`,
     `family`, `prefix`, `exact`, `covering`, `path`, `regexp`, `community`,
     `community-list`, `as-path-list`, `protocol`). Drop duplicate `aspath`.
   - Replace `| detail <pfx>` with `| limit exact <pfx> | recursive` (or
     `| depth 2`), and replace `show bgp rib status` / `best status` /
     `adj-rib-in status` with `| status` and `| summary`.
   - Fold `show bgp rib protocol <proto>` into `show bgp rib | limit protocol <proto>`,
     `show bgp rib best` into `| best`, and `show bgp adj-rib-in pre-policy`
     into `| pre-policy` (replacing ad-hoc `| peer` with `| limit peer`).
   - The bare `show bgp adj-rib-in` joins this subject as a list of route
     rows (amended 2026-12-08; see "Keyed answers and the row-key
     declaration").
   - Declare the two missing YANG input leaves on `show bgp rib rpf`.
   - Remove or hide redundant `show bgp rib commands`, `events`, and `help`.
4. **Remaining `show bgp` sub-subjects:**
   - Replace `show bgp rs peers` and `show bgp rs status` with bare
     `show bgp rs` (`| limit peer <sel>`, `| status`, `| summary`).
   - Move `show bgp irr prefix <peer>` to `show bgp irr prefix | limit peer <sel>`
     (or `show bgp irr | get prefixes | limit peer <sel>`).
   - Add `answer-shape`, `column-orders`, `| limit name`, `| status`, and
     `| summary` to `show bgp healthcheck`, and `answer-shape: doc` to
     `show bgp decode` and `show bgp encode`.

### Keyed answers and the row-key declaration (amended 2026-12-08)

The release fix `spec-show-bgp-operators-over-identity-keyed-rows` keeps the
shipped answers as they are and makes `| resolve` and `| origin` decorate the
two that are maps keyed by the peer's IP address. For them it adds a
declaration of the row key's name: the `identity-key` member of the Stage 1
command declaration (`pkg/plugin/rpc` `CommandDecl`), its leaf in the engine
module's `declare-registration` `list command`, its Stage 1 check, the
per-command registry of the command package, and the key arm of the walk both
operators share. The payload rule "List of rows with identity field"
(`docs/architecture/cli/output-and-pipes.md`, "How to structure a command
payload so pipes work": "Never use a map keyed by identity") is this spec's
work, and it removes every such map from `show bgp*`:

| Keyed answer at HEAD | What this spec makes it |
|----------------------|-------------------------|
| `show bgp peer` and `show bgp peer \| extensive`: `peers` keyed by the peer's IP (`handleBgpPeerList`, `buildPeerDetailResponse`) | `peers[]` of `show bgp` (layout item 1), each row holding the IP under `address` and the configured name under `peer` |
| bare `show bgp adj-rib-in`: `adj-rib-in` keyed by the peer's IP, each value a list of route objects that hold no address (`(*AdjRIBInManager).show`) | a list of route rows in the `show bgp rib` subject, beside `\| pre-policy` (layout item 3). Each route row holds the peer's IP under `address` and the configured name under `peer`, the route-row keys of `spec-show-bgp-rib-best-row-top-level-fields` (its D-5). The spelling of the view is settled in this spec's design phase; its answer is never a map keyed by peer |
| `show bgp adj-rib-in pre-policy` (amended 2026-12-08, second amendment): no keyed map, but the one view of the subject that names the peer's IP `peer`. Each row of `routes` holds the IP under `peer`, the configured name under `peer-name`, then `peer-owner` and `connection-id`; the next hop at the top; and five attributes (`as-path`, `origin`, `med`, `local-preference`, `community`) twice, at the top and under `attributes`, where every attribute is an object holding its `value` and its three flags (`prePolicyViewPath.row`, `appendPrePolicyAttributes`). Its `coverage` `families` rows hold the IP under `peer` and the name under `peer-name` for an observed session (`(*prePolicyView).addSession`), and the watched name under `peer` for a peer with no observed session (`(*prePolicyStore).snapshot`) | the `\| pre-policy` view of the `show bgp rib` subject (layout item 3), whose route rows take the keys of the bare view (AC-K2) and of the route rows of `spec-show-bgp-rib-best-row-top-level-fields` (its D-5): the peer's IP under `address`, the configured name under `peer` when the session has one, and the path attributes under `attributes` once, none copied to the top. `peer-name` is retired, so `\| resolve` decorates `address` (`address-name`) as on every other view. A coverage row holds the IP under `address` for an observed session, and the configured or watched name under `peer`, so `peer` never holds an IP. `peer-owner` and `connection-id` stay: they name the session, not the peer. The inner form of an attribute (a bare value, as the route row writes it, or its value beside its flags) is settled in this spec's design phase, so that a chain written for a route row answers on this view (AC-K6) |
| `show bgp rib status`: `route-counts` keyed by the peer's IP, `route-counts-by-owner` and `gr-state` keyed by owner id (`(*RIBManager).statusWithPrefixCounts`) | the answer of `show bgp rib \| status` (layout item 3), each of the three a list of rows holding its identity as a field: the peer's IP under `address`, the owner id under a named field. The answer declares `address` as an address field, so `\| resolve` and `\| origin` reach `route-counts` through the field walk; the refusal the release fix keeps there (its D-1) ends with the one-document declaration |
| `show bgp adj-rib-in status`: `peers` maps the peer's IP to a route count (its declaration's comment in `adj_rib_in/rib.go` `commandDecls`; declared `doc`, since the values are scalars) | part of the answer of `show bgp rib \| status` (layout item 3): a list of rows, each holding the peer's IP under `address` and its count |
| any other `show bgp*` answer this spec's census finds keyed by identity | a list of rows holding that identity as a field, the same way |

Two obligations travel with the conversion:

- **Converting a command's answer deletes that command's `identity-key`
  declaration in the same work** (`ai/rules/no-layering.md`), in its
  `registry.Registration` and in the `sdk.Registration` it sends at Stage 1, so
  `./le plugin declarations check` stays green. `show bgp peer` loses it when
  its rows become `peers[]` of `show bgp`; the Adj-RIB-In plugin loses it when
  its answer becomes route rows.
- **The work that converts Ze's last keyed answer deletes the `identity-key`
  mechanism whole:** the member of `rpc.CommandDecl`, its leaf in
  `ze-plugin-engine.yang`, its Stage 1 check, the per-command registry, the key
  arm of the walk, and every page that describes them. No third-party keyed
  answer keeps it alive: the payload rule makes every answer a list of rows,
  and the plugin protocol and SDK owe no backward compatibility before the
  first release (`ai/META-DECISIONS.md`, "Ze is pre-release"). Decided by the
  main session on 2026-12-08 from that rule and the payload rule.

## Current Behavior

The design phase reads every `show bgp*` producer. The keyed answers the
amendment of 2026-12-08 names were read at HEAD on 2026-12-08:

**Source files read:**
- [ ] `internal/component/bgp/plugins/cmd/peer/peer.go` - `handleBgpPeerList` writes the bare peer rows into a map keyed by `p.Address.String()` under `peers`; `buildPeerDetailResponse` writes the `| extensive` rows into a map keyed the same way. No bare row holds the address as a field
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` - `(*AdjRIBInManager).show` answers `{"adj-rib-in": {<peer IP>: [route object, ...]}}`; no route object holds the peer address
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib.go` - `commandDecls` declares `show bgp adj-rib-in` with shape `map` and `show bgp adj-rib-in status` with shape `doc`, whose `peers` member maps a peer address to a route count
- [ ] `internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go` - `prePolicyViewPath.row` writes the peer's IP under `routeKeyPeer` (`peer`) and the name under `routeKeyPeerName` (`peer-name`), the next hop at the top, and calls `appendPrePolicyAttributes`, which nests every attribute under `attributes` as an object holding `value` and three flags and copies `as-path`, `origin`, `med`, `local-preference` and `community` to the top; `(*prePolicyView).addSession` writes a coverage row with the IP under `peer` and the name under `peer-name`, and `(*prePolicyStore).snapshot` writes the watched name under `peer` for a peer with no observed session (read 2026-12-08, second amendment)
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - `(*RIBManager).status` calls `statusWithPrefixCounts`, which builds the per-peer counts keyed by peer address (`newRIBStatusCounts`, `counts.add`) beside members keyed by owner id

**Behavior to preserve:** filled in the design phase.

**Behavior to change:** the keyed answers above become lists of rows (Task, "Keyed answers and the row-key declaration").

## Data Flow

### Entry Point
- An operator, a script or an API client runs a `show bgp*` command on any surface. Filled in the design phase.

### Transformation Path
1. Filled in the design phase.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Handler to pipe layer | the decoded answer, a list of rows under a named envelope key | No |

### Integration Points
- The per-command declarations of `internal/component/command` (shape, columns, address fields, and the row key this spec deletes).

## Acceptance Criteria

The design phase completes this table. The rows below carry the amendment of
2026-12-08 and are not to be dropped.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-K1 | `show bgp \| json`, with peers at `192.0.2.1` and `2001:db8::1` | `peers` is a JSON array, and each row holds its peer's IP under `address` | none: a `peers` object keyed by address is the shape this spec removes |
| AC-K2 | the bare Adj-RIB-In view of the `show bgp rib` subject, `\| json`, with two peers holding routes | the answer is a JSON array of route rows, each holding its peer's IP under `address`, and its configured name under `peer` when the session has one | a route row of a session with no configured name holds no `peer`, as a peer row does |
| AC-K3 | `show bgp rib \| status \| json`, then the same with `\| resolve` | `route-counts`, `route-counts-by-owner` and `gr-state` are JSON arrays of rows, each row holding its identity as a field; under `\| resolve` each `route-counts` row gains `address-name` | an `address-name` holding the empty string when the reverse lookup fails, as beside any field |
| AC-K4 | each command this spec converts, after its conversion | neither of its two registrations declares `identity-key`, and `./le plugin declarations check` passes | none: a declaration left on a converted command acts on nothing and states something false |
| AC-K5 | after Ze's last keyed answer is converted: a Stage 1 line whose command entry carries `identity-key`; `ze show plugin declarations \| json`; the member test of the engine module (`TestDeclareRegistrationCommandModelsEveryMember`, added by the release fix) | the strict Stage 1 decoder refuses the line for the member it does not know; no command entry holds `identity-key`; the member test passes with `rpc.CommandDecl` and the module's `list command` both without the member | none: the mechanism serves no answer once the last keyed map is gone |
| AC-K6 | the pre-policy view of the `show bgp rib` subject, `\| json`, with a route from a session configured with the name `edge1` at `192.0.2.1`, a route from a session with no name at `192.0.2.2`, and a watched peer with no observed session; then the same with `\| resolve` | each route row holds `"address": "192.0.2.1"` and `"peer": "edge1"`, or `"address": "192.0.2.2"` and no `peer`, and its path attributes under `attributes` alone, no attribute key at the top; each coverage row of an observed session holds its IP under `address`; no row holds `peer-name`, and no `peer` holds an IP; under `\| resolve` each route row gains `address-name` | `peer-owner`, `connection-id`, `family`, `prefix` and `path-id` stay at the top: they name the session or the route, and none is a path attribute |

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| R-K1 | This spec runs after the first release, when the plugin SDK may owe compatibility, and deleting `identity-key` then removes a released member | `ai/META-DECISIONS.md` frees the protocol from backward compatibility only "Before the first release"; this spec is filed post-release and may run either side of it | the release fix documents the member as serving Ze's own keyed answers only, removed with them, and tells a plugin author to answer a list of rows, so no published page invites a third party to build on it. The design phase reads the compatibility rule in force when it runs; the deletion stays owned here | open |
| R-K2 | A converted command keeps its `identity-key` declaration | a stale declaration decorates nothing because the walk finds no keyed rows, so no answer and no test goes red | AC-K4 is checked per conversion; the review of each conversion searches both registrations for the member | open |
| R-K3 | The census misses a keyed answer, and the mechanism is deleted while a Ze answer still needs it | an answer keyed by identity that this spec's census does not list | the census of the design phase searches every `show bgp*` producer for a map keyed by identity; the deletion is the last step and runs after every conversion has landed | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show bgp \| json` through `ze cli -c` | → | the `peers[]` rows of `show bgp` | named in the design phase (AC-K1) |
| `show bgp rib \| status \| resolve \| json` through `ze cli -c` | → | the status rows and the field walk | named in the design phase (AC-K3) |
| the pre-policy view of `show bgp rib`, `\| json` and `\| resolve \| json`, through `ze cli -c` | → | the pre-policy route and coverage rows | named in the design phase (AC-K6) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| named in the design phase | AC-K1 to AC-K6 | |

## Implementation Steps

Written in the design phase. The amendment of 2026-12-08 fixes one ordering:
each conversion deletes its command's `identity-key` declaration (AC-K4), and
the deletion of the mechanism (AC-K5) is the last step, after every keyed
answer is converted.

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/bgp/plugins/cmd/peer/`, the same for each package of `## Subsystems changed`, `./le test functional ui`, `./le plugin declarations check`, and `./le go lint run scope` for each changed package

## Subsystems changed

- `internal/component/bgp/plugins/cmd/peer` - unify `show bgp` tree, retire `show bgp family`, `show bgp peer`, `show bgp peer history`, `show bgp peer rib`, and `show bgp health`, enforce per-peer `cli:show bgp` bus authorization on `handleBgpOverview`, migrate `fetchRIBSummary` to `show bgp rib | status` list rows, and delete `show bgp peer`'s `identity-key` declaration.
- `internal/component/bgp/yang` - remove retired `rpc overview-family`, `rpc peer-list`, `rpc peer-history`, `rpc peer-rib`, and `rpc bgp-health` while preserving `grouping overview-family-input` for `ze-bgp-reset-cmd.yang`.
- `internal/component/bgp/plugins/cmd/rib` - unify `show bgp rib` pipes under `| limit`, `| best`, `| status`, `| summary`, `| pre-policy`, and `| adj-rib-in`, forward `| pre-policy` and `| adj-rib-in` to hidden internal `bgp-adj-rib-in` commands via `ForwardToPlugin`, declare `family` and `source` YANG leaves on `show bgp rib rpf`, retire `show bgp rib best`, `best status`, `status`, `protocol`, `commands`, `events`, and `help`, and declare `address` as an address field on `show bgp rib`.
- `internal/component/bgp/plugins/rib` - unify `show bgp rib` narrowing under `| limit <key> <val>`, drop duplicate `aspath`, attach provenance fields lazily under `| recursive` / `| depth 2` in place of `| detail <pfx>`, convert `route-counts`, `route-counts-by-owner`, and `gr-state` in `| status` to lists of rows holding identity fields, and retire separate `best`/`status`/`protocol`/`commands`/`events`/`help` handlers.
- `internal/component/bgp/plugins/adj_rib_in` - convert bare `adj-rib-in` and `status` `peers` maps into flat lists of rows holding `address` (and `peer`), move `pre-policy` filters to `| limit`, give the pre-policy route and coverage rows `address` for the IP and `peer` for the configured name with the attributes nested once (AC-K6), hide internal dispatch paths behind `show bgp rib`, and delete `identity-key` declarations.
- `internal/component/bgp/plugins/rpki` - collapse all six RPKI commands into one rich lazy `show bgp rpki` tree (`| status`, `| summary`, `| get cache-servers`/`| cache`, `| get roas`/`| roas`, `| get aspas`/`| aspas`, `| limit prefix`, `| limit asn`).
- `internal/component/bgp/plugins/rs` - replace `show bgp rs peers` and `show bgp rs status` with bare `show bgp rs` (`| limit peer`, `| status`, `| summary`).
- `internal/component/bgp/plugins/filter_irr` - move `show bgp irr prefix <peer>` to `| limit peer`, add `| status`/`| summary`/`| limit asn` to `show bgp irr`, and migrate `readmit_engine.go` and `register.go` from `show bgp peer` (`cli:show bgp peer`) and map-keyed `peers` to `show bgp` (`cli:show bgp`) and `peers[]` list rows.
- `internal/component/bgp/plugins/healthcheck` - wrap bare array in `{"probes": [...]}` envelope, upgrade `ShapeMap` to `ShapeTab` with `Columns`, replace positional `<name>` with `| limit name`, and add `| status` and `| summary`.
- `internal/component/bgp/cli` - register `command.ShapeDoc` and empty `AddressFields` for `show bgp decode` and `show bgp encode`.
- `internal/component/bgp/plugins/bmp` - migrate `bmp.go` and `register.go` from `show bgp rib protocol` (`cli:show bgp rib protocol`) to `show bgp rib | limit protocol bmp` (`cli:show bgp rib`).
- `internal/component/bgp/plugins/cmd/policy` - update refusal hints citing `show bgp peer` to `show bgp`.
- `internal/component/bgp/plugins/gr` - update doctor fix strings citing `show bgp peer` to `show bgp`.
- `internal/component/bgp/plugins/nlri/mup` - update diagnostic fix strings citing `show bgp peer` to `show bgp`.
- `internal/component/bgp/plugins/role` - update doctor fix strings citing `show bgp peer` to `show bgp`.
- `internal/component/bgp/plugins/rr` - update doctor fix strings citing `show bgp peer` to `show bgp`.
- `internal/component/bgp/plugins/watchdog` - update doctor fix strings citing `show bgp peer` to `show bgp`.
- `internal/component/bgp/reactor` - update doctor remedy and example strings citing `show bgp peer` to `show bgp`.
- `internal/component/bgp/redistribute` - update redistribution fix string citing `show bgp peer` to `show bgp`.
- `internal/component/command` - with Ze's last keyed answer: delete the per-command row-key registry and the key arm of the walk `| resolve` and `| origin` share.
- `pkg/plugin/rpc` - add `Keys []string` to `PipeDecl` for plugin-declared keyed `| limit` pipes; with Ze's last keyed answer: delete the `identity-key` member of `CommandDecl`.
- `internal/component/plugin/server` - validate and register `PipeDecl.Keys` in Stage 1; with Ze's last keyed answer: delete the Stage 1 check and registration of `identity-key`.
- `internal/core/ipc/yang` - add `leaf argument` and `leaf-list keys` to `list pipe` and, with Ze's last keyed answer, delete the `identity-key` leaf of `declare-registration` `list command`, regenerating the compiled module.
- `internal/core/diagnostic` - update diagnostic example string citing `ze show bgp peer` to `ze show bgp`.
- `internal/component/api/rest` - migrate `handlePeerByName` and `handleRIB` from `show bgp peer` and `show bgp rib best | family` to `show bgp | limit peer <name> | recursive` and `show bgp rib [| best] | limit family <fam>` decoding `peers[]` list rows.
- `internal/component/lg` - migrate `handler_api.go` and `handler_rfc8522.go` from `show bgp peer`, `show bgp rib best | family`, and `show bgp rib protocol bmp | limit peer` to `show bgp`, `show bgp rib | best | limit family`, and `show bgp rib | limit protocol bmp | limit peer` decoding `peers[]` list rows.
- `internal/component/cli` - migrate `client/main.go` and `model_dashboard.go` from `show bgp peer` map-keyed `peers` to `show bgp` list-keyed `peers[]`.
- `internal/component/mcp` - update MCP tool schema descriptions citing `show bgp peer` to `show bgp`.
- `internal/component/web/fleetui` - update console presets and sample output citing `show bgp peer` to `show bgp`.
- `internal/plugins/completion` - migrate `peers.go` from `show bgp peer` map-keyed `peers` to `show bgp` list-keyed `peers[]`.
- `internal/plugins/flowspec-firewall` - update `register_tables.go` command string from `show bgp rib best | family ipv4/flow` to `show bgp rib | best | limit family ipv4/flow`.
- `internal/plugins/help` - update `help_ai.go` command examples and reference lines for Stage 3 `show bgp*`.
- `internal/plugins/skills` - update shipped skill files (`ze-commands.md`, `ze-diagnostics.md`, `ze-full.md`) from retired `show bgp peer` / `show bgp rib best` to Stage 3 syntax.
- `internal/plugins/diag` - update `capture_raw.go` hint string citing `ze show bgp peer` to `ze show bgp`.
- `internal/exabgp/bridge` - migrate `bridge_declarations.go`, `bridge_status.go`, and `bridge_show_neighbor.go` from `show bgp peer` (`cli:show bgp peer`) and map-keyed `peers` to `show bgp` (`cli:show bgp`) and `peers[]` list rows.
- `internal/chaos/inprocess` - migrate `state_checker.go` from `show bgp rib status` to `show bgp rib | status` list rows.
- `cmd/ze` - update `ze_core_pipe.go` and `ze_core_usage.go` examples citing `show bgp peer` to `show bgp`.
- `internal/le/cli/dispatch` - update `selftest.go` dispatch targets from `show bgp peer` / `show bgp health` to `show bgp` / `show bgp | status`.
- `internal/le/interoplab/bgp` - migrate interop BGP helpers from retired `show bgp peer`, `show bgp rib status`, `show bgp rib best`, `show bgp rpki status`, `show bgp adj-rib-in`, and `cli:show bgp peer` to Stage 3 commands and list payloads.
- `internal/le/site/terminaldemo` - update terminal demo scripts and validators citing retired `show bgp*` commands to Stage 3 syntax.

## Required Reading

- [ ] `ai/doors/system.md` - external API and third-party plugin contracts
  → Constraint: `pkg/plugin/rpc` is a published contract; deleting `identity-key` changes it on purpose, with its pages, never as a side effect (R-K1)
- [ ] `ai/doors/commands-cli.md` - CLI grammar and pipe boundaries
- [ ] `ai/doors/bgp-plugins.md` - BGP plugin dual-declaration rules (`./le plugin declarations check`)
  → Constraint: a converted command's `identity-key` is deleted from both of its registrations at once (AC-K4)
- [ ] `docs/architecture/api/commands.md` - Design decisions
- [ ] `docs/architecture/cli/output-and-pipes.md` - structured-tree and pipe rationale
  → Constraint: "Never use a map keyed by identity": every keyed `show bgp*` answer becomes a list of rows holding its identity as a field
- [ ] `plan/records/ruling-cli-structured-tree-and-pipes.md` - owner rulings
- [ ] `plan/release/fixes/spec-show-bgp-operators-over-identity-keyed-rows.md` - the row-key declaration and the key arm this spec deletes
  → Constraint: the release fix's D-0b and R-7 cite this spec's two obligations; a change to them here changes what that spec rests on
