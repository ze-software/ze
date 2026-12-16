# Spec: show-rib-4-bgp-commands

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-1-command-providers` (provider registry, partition merging, leftover-word refusal reading registered redirects), `spec-show-rib-2-plugin-declaration` (Stage 1 provider declaration, canonical-line authorization, forwarding to the hidden RPC), `spec-show-rib-3-sysrib` (shared keys, views, selector and envelope rules E-1..E-5 of `show rib`, `show rib rpf`, and the registered leftover-word redirect of its C-3 that this child moves). Lands in one implementation commit with `spec-show-rib-5-bgp-rib`, `spec-show-rib-6-bmp` (its `bmp` provider answers `show rib bmp`, and its senders leave `show bgp rib \| limit protocol bmp`, in the commit that deletes `show bgp rib`, today the only path to BMP's routes), `spec-show-rib-11-bgp-received`, `spec-show-rib-12-bgp-product-senders`, `spec-show-rib-13-bgp-tooling-senders` and `spec-show-rib-14-bgp-example-rename` (A-1, A-2). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-15 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 4 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. This child makes BGP's table a protocol provider of `show rib`. `bgp-cmd-rib` registers the `bgp` provider: its extra `| limit` keys with their value kinds, its sugar views, its supported canonical families, and one hidden engine-side RPC, `request bgp rib provider-query`, whose handler is today's routing of a query between `bgp-rib` and `bgp-adj-rib-in` (`forwardRibRoutes`), forwarding every line but the Adj-RIB-In views to `bgp-rib`'s hidden plugin command `request bgp rib query-routes` (child 5) (D-1), so `show rib bgp` and `show rib | limit protocol bgp` answer what `show bgp rib` answers today (umbrella D-1, D-2). It deletes `show bgp rib` and `show bgp rib rpf` with their YANG, pipe declarations, default selector and child boundary, and the `| sent` view (Choice C-2 of the original, decided 2026-12-13). Afterwards `rib` after `show bgp` is an unknown child word: by the `docs/architecture/api/commands.md` Design decisions rows of 2026-12-14, a word typed after `show bgp` is never a peer and the peers are their own subject `show bgp peer` (landed in f3e38d2d71); umbrella D-5's "peer value" is superseded by those rows. It moves BGP's registered leftover-word redirect (child 3, C-3) from `show bgp rib` onto the `bgp` provider, converts `fetchRIBSummary`, the AI help, the skill bundles and the command-meta tests, and converts the functional tests, docs and demos that name `show bgp rib` or `show bgp rib rpf` as a command. The other users of the two spellings are converted, in the same commit, by the siblings the main session split off on 2026-12-15 because one spec could not carry the reading their directories owe: child 11 (`bgp-adj-rib-in` texts and the reactor), child 12 (Looking Glass, REST, gRPC, MCP, flowspec-firewall), child 13 (tooling, fixtures, chaos) and child 14 (example strings in comments and tests, by scripted rename); BMP's senders are child 6's, and the producer of the rows (`bgp-rib`'s hidden query RPC, its envelope and `| best`) is child 5's. Two rulings since the approval bind it. Ruling 2 (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed: "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move"): the deleted spellings get Ze's ordinary refusal and nothing recognises them. Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT"): no authorization-profile migration is owed.

| Command today | What it answers today | After this child |
|---------------|-----------------------|------------------|
| `show bgp rib` with its views (`\| received`, `\| advertised`, `\| sent`, `\| sent-received`, `\| candidates`, `\| best`, `\| reason`, `\| adj-rib-in`, `\| pre-policy`, `\| status`, `\| summary`, `\| count`, `\| totals`, `\| histogram`, `\| graph`) | BGP's own table, every family, through `bgp-cmd-rib` forwarding to `bgp-rib` or `bgp-adj-rib-in` | `show rib bgp` / `show rib \| limit protocol bgp` with the same keys and views; `\| sent` is an ordinary unknown view; `rib` after `show bgp` is an unknown child word |
| `show bgp rib rpf family <f> address <a>` | Longest-match RPF lookup in the system Loc-RIB | `show rib rpf family <f> address <a>` (child 3); `show bgp rib rpf` goes with its parent |
| `show bgp rib \| status` dispatched by `fetchRIBSummary` | The route counts of `show bgp`, `show bgp peer` and `show bgp \| summary` | `show rib \| limit protocol bgp \| status` |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/commands.md` - "Design decisions".
  -> Decision: a command path names the subject and stops; scope, presentation and format are pipe operations (2026-08-21).
  -> Decision: no backward compatibility to earlier command spellings; a former spelling gets the ordinary refusal (2026-12-13).
  -> Decision: the BGP peers are their own subject `show bgp peer`; a word after `show bgp` is never a peer (2026-12-14).
  -> Constraint: `| limit` is pre-processing before any answer-replacing view (2026-12-12).
  -> Constraint: every `| limit` key declares its value kind (2026-12-10).
- [ ] `plan/release/features/spec-show-rib-3-sysrib.md` - "Envelope rules" E-1..E-5 and Choice C-3.
  -> Constraint: every provider row carries every core key, `null` where BGP holds no value; `selected` is BGP's own choice; `table` is `default`.
  -> Constraint: BGP's leftover-word redirect is registered by its owner; child 1 derives nothing.
- [ ] `ai/doors/system.md`.
  -> Constraint: a plugin can run in another process, so the provider's hidden RPC is reached through the dispatcher, never a Go call ("A plugin can run in another process").
  -> Constraint: a command is declared once and reaches every interface ("One schema, one command registry, every interface").
- [ ] `internal/component/bgp/plugins/cmd/README.md`, `internal/component/bgp/README.md`, `docs/architecture/bgp/README.md`, `internal/plugins/help/README.md`, `internal/plugins/skills/README.md`, `internal/plugins/meta/README.md`.
  -> Constraint: `cmd/rib` is the CLI proxy forwarding RIB commands to the RIB plugins; RIB state lives in removable plugins, never in the engine.

**Key insights:**
- `bgp-cmd-rib` is an engine-side command module: `forwardRibRoutes` reads the validated pipe operations and forwards the line to `bgp-rib` (today by the plugin command of the same name, `show bgp rib`) or to a hidden `bgp-adj-rib-in` command. Registering that handler under a name of its own, `request bgp rib provider-query`, as the `bgp` provider's hidden RPC, and pointing its `bgp-rib` forward at child 5's `request bgp rib query-routes`, keeps the routing in one place, reaches both plugins in either placement, and gives each name one owner, so no lookup returns to its caller (D-1).
- `show bgp rib | limit protocol bmp` is today the only path to BMP's monitored routes. Child 6's `bmp` provider answers `show rib bmp` in the implementation commit that deletes `show bgp rib`, so no commit leaves BMP's routes unreachable.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/plugins/cmd/rib/rib.go` - constants `cmdRibShow` (`show bgp rib`), `cmdRibRPF` (`show bgp rib rpf`); the hidden `bgp-adj-rib-in` commands `request bgp adj-rib-in query-routes`, `query-pre-policy`, `query-status`; the views `received`, `advertised`, `sent`, `sent-received`, `candidates`, `best`, `reason`, `adj-rib-in`, `pre-policy`, `status`, `summary`, `count`, `totals`, `histogram`, `graph` and pipes `first`, `last`, `match`, `depth`, `recursive`, `cidr-only`; the `| limit` keys `peer`, `family`, `prefix`, `community` (row fields) and `exact`, `covering`, `longest-match`, `path`, `regexp`, `community-list`, `as-path-list`, `protocol`, `asn`, with the kinds they name by string; `init` registers `forwardRibRoutes` and `forwardRibRPF` as RPCs whose `PluginCommand` is the path, beside the clear, inject, withdraw, fastpath and fleet-source RPCs, which keep their paths. `forwardRibRoutes` forwards to `bgp-rib` by the command name `show bgp rib`, or to `bgp-adj-rib-in` by hidden command name.
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline.go` - the row keys include `stale` and `stale-level` (`rowKeyStale`, `rowKeyStaleLevel`); `showRow` is the row `show bgp rib` and `show bgp rib | limit protocol` answer. No `origin` or `rpki` limit key exists today (read only to know what child 5 adds; the directory is child 5's).
- [ ] `internal/component/bgp/plugins/cmd/peer/summary.go` - `ribStatusLine` builds `show bgp rib`, then `| limit peer <addrs>` and `| limit family <fam>` when given, then `| status`; `fetchRIBSummary` dispatches it as the operator with `RendersResidualChain`, and on any error, an absent dispatcher or a non-done status returns an empty snapshot whose pointer fields stay nil, so the route-count keys are omitted rather than written as zero.
- [ ] `internal/component/bgp/plugin/register_rib_value_kinds.go` - `ribWordBelongs`, the `Belongs` of `ip-prefix-fragment`, answers for a word the fragment check refused: an AS number -> `asn`, a registered family -> `family`, a community -> `community`, a mistyped IP form (`mistypedIPForm`: only digits, hex letters, dots, colons, a slash, and at least one punctuation) -> no key, a peer selection -> `peer`; the four key names are constants of this file. Child 3 turns it into a registered leftover-word redirect for `show bgp rib`.
- [ ] `internal/plugins/help/help_ai.go` - `printRIBPipeline` prints `show bgp rib` usage lines, its scopes (`| sent` among them), its `| limit protocol <protocol>` filter (e.g. `bmp`), and eight `show bgp rib` examples.
- [ ] The users of `show bgp rib` and `show bgp rib rpf`, found by `git grep 'show bgp rib'` on 2026-12-15 (census below).

**Behavior to preserve:**
- Every query `show bgp rib` answers today (every key, every view, every family, the Adj-RIB-In and pre-policy views, `| reason`, `| graph`) stays answerable through `show rib bgp`, with no field lost.
- `clear bgp rib in|out|out-excluding-owner`, `request bgp rib inject|withdraw|fastpath` and `show fleet source bgp-rib` keep their paths.
- `show bgp`, `show bgp peer` and `show bgp | summary` keep their answers, the RIB's counts included, and still omit those counts when the RIB cannot answer.
- `| limit` before views (2026-12-12); `| where` filters the answer.

**Behavior to change:**
- `show rib bgp` and `show rib | limit protocol bgp` reach BGP's provider; bare `show rib bgp` answers BGP's received routes.
- `show bgp rib`, `show bgp rib rpf` and the `| sent` view are deleted and get the ordinary refusal (Ruling 2).
- A leftover word after `show rib bgp` is refused with the `| limit` key BGP's redirect names.
- `| limit origin`, `| limit rpki` and `| limit stale` are declared by this child on the `bgp` provider with their enumerated kinds; `bgp-rib` (child 5) implements the narrowing each one applies (C-1).
- `| hidden` and `| ecmp`, shared views of `show rib` (child 3), answer over BGP's rows: `hidden` and `hidden-reason` mark every candidacy exclusion and `ecmp-paths` counts an equal-cost group (child 5).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| BGP RIB command module | `internal/component/bgp/plugins/cmd/rib/rib.go` `forwardRibRoutes`, `registerPipeFilters`, `registerTailJudgment` | Declares `show bgp rib`, its keys, views, selector and child boundary, and routes each line to `bgp-rib` or `bgp-adj-rib-in` | Replaces the operator path: the same declarations become the `bgp` provider's extra keys and views on `show rib`, and `forwardRibRoutes` becomes the handler of the provider's hidden RPC. `show bgp rib`, its selector (now `show rib`'s, child 3) and its child boundary are deleted, not kept beside |
| Plugin-to-plugin hidden plumbing RPCs | `internal/component/bgp/plugins/adj_rib_in/rib.go` `commandDecls` (`Hidden`), `pluginserver.Dispatcher.ForwardToPlugin` | `bgp-cmd-rib` forwards `\| adj-rib-in` and `\| pre-policy` to hidden `bgp-adj-rib-in` commands | Extended: the provider's hidden RPC `request bgp rib provider-query` is an engine-side RPC of `bgp-cmd-rib`, hidden by the `ze:hidden` of its node, whose handler forwards as today: to the hidden `bgp-adj-rib-in` commands, which stay as they are (their texts are child 11's), and to `bgp-rib`'s hidden plugin command `request bgp rib query-routes` (child 5) by the same `ForwardToPlugin` (D-1) |
| Protocol provider registry | Child 1 (`spec-show-rib-1-command-providers`), child 2 (Stage 1 and forwarding) | Does not exist before child 1 | Used: `bgp-cmd-rib` registers one provider `(show rib, bgp)` from its `init()`, and the same declaration at Stage 1 when forked |
| Registered leftover-word redirect | Child 3 C-3 (`internal/component/bgp/plugin`, from `ribWordBelongs`), read by child 1's refusal | Names the `\| limit` key a leftover word after `show bgp rib` most likely meant | Moved: registered for the `bgp` provider of `show rib` instead, with the IP choices of `show rib`'s selector tried first (D-2); the `show bgp rib` registration is deleted |
| BGP route counts in `show bgp` | `internal/component/bgp/plugins/cmd/peer/summary.go` `ribStatusLine`, `fetchRIBSummary` | Dispatches `show bgp rib \| status` and omits the counts when it cannot answer | Converted: `ribStatusLine` builds `show rib \| limit protocol bgp ...`; the omission on failure is kept |
| Value kinds | `internal/component/bgp/plugin/register_limit_value_kinds.go`, `register_rib_value_kinds.go` | BGP's keys name their kinds by string; `command.RegisterValueKind` panics on a second registration | Extended: three enumerated kinds for `origin`, `rpki`, `stale` (C-1), registered once in `internal/component/bgp/plugin` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The provider's hidden RPC `request bgp rib provider-query` is an engine-side handler reached through the dispatcher's lookup (child 2), and it reaches `bgp-rib` and `bgp-adj-rib-in` through `ForwardToPlugin` (DirectBridge internal, RPC forked) as `show bgp rib` does today; AC-9 proves forked and internal alike |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Adding a command to one interface by hand is the defect." | agrees | No interface learns `show rib bgp` by hand: every surface reaches it through the registry; hand-written example strings are converted, not added |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | The provider and its kinds register from `ze_bgp` packages' `init()`; a build without `ze_bgp` has no `bgp` provider and `show rib bgp` is refused by the `route-protocol` kind (child 3, AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` (primary design document) | "The pipe wins: a command path names the subject and stops" | agrees | BGP's table is the subject `show rib` scoped by `\| limit protocol bgp`; its scopes and presentations stay views; `show bgp rib` is deleted |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it" | agrees | BGP's provider replaces the generic `\| status`, `\| summary`, `\| count`, `\| totals`, `\| histogram` with its own of the same data format, as `show bgp rib` does today; the provider dispatch that departs from this row is child 1's |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | No graceful-restart or storage change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No renderer change; the envelope's counters render above `routes` (child 3) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Superseded for the peers by the 2026-12-14 rows; this child changes no peer view, and `RegisterChildBoundary` on `show bgp` keeps confining its pipes once `show bgp rib` is gone |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Each operational subject owns one rich, logically nested data tree" | agrees | BGP's table joins the one routing-table subject `show rib` instead of a second subject under `show bgp`; heavy BGP tables stay behind `\| limit protocol bgp`, never in bare `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | Every keyed narrowing, the C-1 keys included, is `\| limit <key> <value>`; no single-key pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | BGP's answers stay lists of rows; the status rows `fetchRIBSummary` reads keep `address`, `owner`, `peer` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | No peer-row field changes; only the line that fetches the RIB's counts |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Uniform route payload shape and pipe lookup" | agrees | This child keeps what it relies on: BGP's path attributes nested under `attributes` (provider row contract), reachable by nested pipe lookup. The departure from the row's separation of route facts from path attributes (BGP's route metadata moving under `attributes`) is child 5's, its C-2 (Option A, Thomas 2026-12-15), not this child's; the row's `show bgp rib` wording is reworded to `show rib bgp` in this work (umbrella D-7), and its `show bgp rib best` by child 5 |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show bgp rib`'s selector is deleted with it; `show rib` declares the one selector (child 3); the provider declares none, being reached through that selector's `protocol` choice |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "When the one word typed after a command names a view that command registers" | agrees | The row takes a view from the one word typed after a command, never from two or more; after `show rib bgp` the word is the second, so a word naming a view of BGP's provider runs no view: `show rib bgp received` is refused with the one fix `show rib bgp \| received`, and the view runs only through the pipe (AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "A word left over after a command's declared grammar" | agrees | A leftover word after `show rib bgp` is refused with a problem, a why and the fix BGP's registered redirect names (AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Every key of BGP's provider declares its kind, the C-1 keys included; the row's example `protocol` on `show bgp rib` is reworded to `protocol` on `show rib` in this work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | `show rib bgp \| limit family ipv4` is refused by the `address-family` kind and Tab offers the registered names; the row's `show bgp rib` is reworded to `show rib bgp` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | `show bgp rib`, `show bgp rib rpf` and `\| sent` are deleted with the ordinary refusal, and no message names them (AC-4, AC-5) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No BGP view is named `rpf` or `nexthop`, `show rib`'s children; child 1 refuses such a clash for providers |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "A configured object whose name is the word of a child command" | agrees | The rule is unchanged; once `show bgp rib` is deleted `rib` is no child word of `show bgp`, which selects no peer (2026-12-14), so a peer named `rib` draws no warning; the row's example becomes false and is reworded with a living child word in this work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | The IP-first selector moves to `show rib` (child 3, which departs to add the protocol choice); after `show rib bgp`, BGP's redirect tries the IP forms first (D-2) and keeps the `\| limit peer` and `\| limit asn` fixes; `\| limit asn` stays a key, never a default |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "`\| limit` is pre-processing" | agrees | BGP's provider keeps refusing a `\| limit` after an answer-replacing view with the reordered line; `fetchRIBSummary` and every converted line put `\| limit` first; the row's examples are reworded to `show rib bgp` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "The BGP peers are their own subject, `show bgp peer`" | agrees | The row leaves `show bgp rib` to the move to `show rib`, which this child makes; no peer word after `show bgp` is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "`show bgp peer` answers the peer rows themselves" | agrees | The peer rows keep their RIB counts through `fetchRIBSummary`; no field is renamed |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "`show bgp \| summary` answers the BGP summary" | agrees | The RIB entries and the table version of the speaker header still come from `fetchRIBSummary`, now on the canonical `show rib` line (AC-7) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | The RIB's `routes-accepted` still reaches the cell through `fetchRIBSummary` (AC-7) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No history change |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | anchored to `internal/component/bgp/plugins/cmd/rib/rib.go` | "The RIB owes no order between different prefixes it sends together" | agrees | No wire emission change |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `ze-rib-cmd.yang` | "Every engine operation names the message it carries" | agrees | No engine operation is added: the provider's hidden RPC `request bgp rib provider-query` is a command registration of `bgp-cmd-rib`, and it forwards to `bgp-rib`'s plugin command as today's RIB commands do |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `ze-rib-cmd.yang` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery change |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `ze-rib-cmd.yang` | "a plugin that only an optional dependency edge loads" | agrees | No boot dependency change |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `ze-rib-cmd.yang` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No bus grant change |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` (`fleet_samples.go`) | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | No fleet change |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` (`fleet_samples.go`) | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | No fleet change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No refresh change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB switch change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "ExaBGP wrapper endpoints request `base64`" | agrees | No event format change |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugin` (`drain.go`) | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No encoding change |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugin` (`drain.go`) | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | No rebuild change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | No config display change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "A `receive > from` list limits who may address a participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "A send and a receive allow-list of message names" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "The bus does not arbitrate between participants" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "One display shows every registered default beside what the operator wrote" | agrees | No bus display change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "An origin NLRI that carries an explicit `path-information`" | agrees | No rail selection change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "The dissemination role graph is compiled once per input generation" | agrees | No role graph change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugin` | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start behavior change; the redirect and the kinds register from `init()` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | BGP and the RIB keep holding the boot; only their commands change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No mandatory-entry change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "ze keeps only the management plane running" | agrees | No boot-failure change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "Keep existing plugin failure handling" | agrees | No failure-handling change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbour retry change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No arbitration or decoration change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | `show rib bgp` is a read command `read-only` covers; authorization runs on the canonical line (child 2) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugin` (`register.go`) | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `internal/component/bgp/plugin/register.go` | "The short form at the edge of the tree is a screen display only" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `internal/component/bgp/plugin/register.go` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `internal/component/bgp/plugin/register.go` | "A validation hint whose line is the line that opens a context" | agrees | No editor change |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `internal/component/bgp/plugin/register.go` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config list change |
| `docs/architecture/config/syntax.md` | Design decisions | anchored to `internal/component/bgp/plugin/register.go` | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | No editor change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `internal/component/bgp/plugin/register.go` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | The provider declaration, the redirect and the kinds stay pure values returned in query mode |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line on any command surface: `show rib bgp`, `show rib bgp | limit peer edge1 | advertised`, `show rib | limit protocol bgp | limit family ipv4/unicast | status`, `show rib bgp member-a`.
- `fetchRIBSummary`, building the RIB counts of `show bgp`, `show bgp peer` and `show bgp | summary`.

### Transformation Path
1. **Registration.** `bgp-cmd-rib`'s `init()` registers the engine-side RPC `request bgp rib provider-query` (handler: today's `forwardRibRoutes`, node hidden in `ze-rib-cmd.yang`) and the provider `(show rib, bgp)` naming it as its hidden RPC; extra keys `peer`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `origin`, `rpki`, `stale` with their kinds; extra views `received`, `advertised`, `sent-received`, `candidates`, `reason`, `adj-rib-in`, `pre-policy`, `graph` and pipes `first`, `last`, `match`, `depth`, `recursive`, `cidr-only`; supported families: every family BGP registers. `internal/component/bgp/plugin` registers BGP's leftover-word redirect for the provider and the kinds of C-1.
2. **Tail judgment and partition** (child 1). `show rib bgp` becomes `show rib | limit protocol bgp`; BGP's keys and views merge into `show rib`'s shared set; a leftover word is refused with the key BGP's redirect names.
3. **Authorization and provider dispatch** (child 2). On the canonical line; then the dispatcher resolves `request bgp rib provider-query` through its normal lookup, engine-side `RegisterRPCs` handlers first, then plugin commands, so it reaches `forwardRibRoutes` in the engine.
4. **BGP routing** (this child). The handler validates the stages as today and forwards `| adj-rib-in`, `| pre-policy` and their `| status` to the hidden `bgp-adj-rib-in` commands, and every other line, `| hidden` and `| ecmp` included, by `ForwardToPlugin` to `bgp-rib`'s plugin command `request bgp rib query-routes` (child 5), a name no engine handler carries.
5. **Answer** (child 5). The D-3 envelope with BGP's rows (provider row contract below).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine -> `bgp-cmd-rib` hidden RPC `request bgp rib provider-query` | Provider dispatch (child 2), engine-side handler found first | No |
| `bgp-cmd-rib` -> `bgp-rib` (`request bgp rib query-routes`), `bgp-adj-rib-in` | `ForwardToPlugin` to hidden plugin commands, internal or forked | No |
| `cmd/peer` -> dispatcher | `fetchRIBSummary` dispatching the canonical line | No |

### Changed-Wire Census

**Search evidence:** `git grep -l 'show bgp rib'` on 2026-12-15 over the whole tree (positive controls: `internal/component/bgp/plugins/cmd/rib/rib.go` `cmdRibShow`, `internal/component/bgp/plugins/cmd/peer/summary.go` `cmdRibShow`, `internal/component/lg/handler_api.go`). Counts outside the directories of children 5 and 6: `test/plugin` 81 files, `test/ui` 14, `test/reload` 11, `docs/guide` 22, `docs/architecture` 15, `docs/features` 5, `internal/test/fixture` 78, `internal/le/interoplab/bgp` 35, `internal/component/lg` 17, `internal/component/command` 14. The directories this child does not own are carried by children 11 to 14, split on 2026-12-15, which land in the same commit.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Command path `show bgp rib` | writer | `internal/component/bgp/plugins/cmd/rib/rib.go` `cmdRibShow`, `registerPipeFilters`, `registerTailJudgment`; `yang/ze-rib-cmd.yang` | Declares the operator path | Deleted; `rib` after `show bgp` is an unknown child word |
| Command path `show bgp rib` | reader (this child) | `internal/component/bgp/plugins/cmd/peer/summary.go` `ribStatusLine`; `internal/plugins/help/help_ai.go` `printRIBPipeline`; `internal/plugins/skills/data`; `internal/plugins/meta/cmd` tests; `cmd/peer`, `cmd/rib` and `bgp/plugin` tests and comments; `test/plugin`, `test/ui`, `test/reload` `.ci` tests of the command; `docs/`, `demos/terminal`, `website/data/command-equivalents.json`, `website/use-cases`, the posts under `website/changes` and `website/blog` | Dispatch lines, help prose, examples | Converted: code senders to `show rib \| limit protocol bgp ...`, operator texts to `show rib bgp ...`, every `\| limit` before every view |
| Command path `show bgp rib` | reader (siblings) | `internal/component/bgp/plugins/adj_rib_in`, `internal/component/bgp/reactor` (child 11); `internal/component/lg`, `api`, `api/rest`, `api/grpc`, `mcp`, `internal/plugins/flowspec-firewall` (child 12); `internal/le/*`, `internal/test/fixture`, `internal/test/runner`, `internal/test/mock/tacacs`, `internal/chaos/inprocess` (child 13); the example-string directories (child 14) | Senders, fixes, comments and test literals | Converted in the same commit by the named child; the survivors of umbrella AC-2, the D-3 files of child 13 and the replay literals of its AC-9 stay (AC-10) |
| Command path `show bgp rib rpf` | writer | `internal/component/bgp/plugins/cmd/rib/rib.go` `cmdRibRPF`, `forwardRibRPF`; `ze-rib-cmd.yang` | Declares the operator path | Deleted (child 3 serves `show rib rpf`; child 5 deletes `rpfLookup`) |
| Command path `show bgp rib rpf` | reader | `cmd/rib` canonical examples and tests; `.ci` tests and docs naming it; the siblings' directories | Examples and dispatch lines | Converted to `show rib rpf ...` by this child for its own directories, tests and docs, by children 11 to 14 for theirs |
| Engine-side hidden RPC `request bgp rib provider-query` and provider `bgp` on `show rib` | writer | `internal/component/bgp/plugins/cmd/rib` (provider registration, RPC registration, its hidden node in `ze-rib-cmd.yang`) | Added | Added |
| Engine-side hidden RPC `request bgp rib provider-query` and provider `bgp` on `show rib` | reader | The dispatcher's provider dispatch (child 2); operators through `show rib bgp`; `fetchRIBSummary`; the senders of children 12 and 13 | New canonical target | Reached only through `show rib \| limit protocol bgp`; a typed call of the hidden RPC is refused (child 2) |
| Hidden plugin command `request bgp rib query-routes` | writer | `internal/component/bgp/plugins/rib` `commandDecls`, `showPipeline` (child 5); its hidden command node in `ze-rib-cmd.yang` (this child, child 5 C-1) | Replaces the plugin command `show bgp rib` | Declared and answered by `bgp-rib` alone; no engine registration carries it |
| Hidden plugin command `request bgp rib query-routes` | reader | `internal/component/bgp/plugins/cmd/rib` `forwardRibRoutes` (this child); the `bmp` provider where it reaches `bgp-rib` (child 6) | `forwardRibRoutes` forwards by `cmdRibShow` today | Retargeted from `show bgp rib` to `request bgp rib query-routes` |
| Field `best-peer` and envelope `best-path` of `\| best` | writer | `internal/component/bgp/plugins/rib/rib_pipeline_best.go` `bestPathEnvelopeKey`, `bestResult` (child 5's directory) | Writes the key and the field | Replaced by child 5 with `routes` and the one BGP row, in the commit shared with this child |
| Field `best-peer` and envelope `best-path` of `\| best` | reader (this child) | `internal/component/bgp/plugins/cmd/rib/rib.go` `fieldBestPeer` and the `\| best` column order; `rib_shape_test.go`, `rib_stage3_test.go`; `internal/component/bgp/plugins/cmd/peer/peer_shape_test.go`, `summary_test.go`; `internal/plugins/help/help_command_plugin_test.go` | Same grep, for `best-peer` and `"best-path"` | Converted in the commit shared with child 5 (AC-13); the other readers are child 5's and children 12 and 13's |
| View `\| sent` of BGP's table | writer | `internal/component/bgp/plugins/cmd/rib/rib.go` `pipeOpSent` | Declared view | Deleted; parsing in `bgp-rib` deleted by child 5 |
| View `\| sent` of BGP's table | reader | `internal/plugins/help/help_ai.go` scopes and example; `.ci` tests and docs using `\| sent` | Example lines | Converted to `\| advertised` |
| `show bgp rib \| limit protocol bmp` | writer | `internal/component/bgp/plugins/cmd/rib/rib.go` (`protocol` key), `bgp-rib` `showProtocolPipeline` | BMP route view through BGP's table | Deleted with `show bgp rib`; `show rib bmp` is child 6's |
| `show bgp rib \| limit protocol bmp` | reader | `internal/component/lg/handler_api.go` `cmdRIBBMPPeer`, `internal/component/bgp/plugins/bmp/cmd_show_view.go` `branchRIB`, `help_ai.go` filter line | BMP route view | Converted by child 6 in the implementation commit shared with this child (Depends, A-2); the help line by this child |

### Integration Points
- Child 1's provider registry: `bgp-cmd-rib` registers `(show rib, bgp)`.
- Child 3's registered leftover-word redirect: re-registered for the provider.
- `pluginserver.RegisterRPCs`: `request bgp rib provider-query` (handler `forwardRibRoutes`) replaces the `show bgp rib` and `show bgp rib rpf` entries; `forwardRibRoutes` forwards to `bgp-rib`'s `request bgp rib query-routes` in place of `show bgp rib`.
- `command.RegisterValueKind`: the three kinds of C-1.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Lines pass tail judgment, partition, canonical authorization and `Dispatcher` (children 1, 2) before the provider |
| No unintended coupling (components stay isolated) | Yes | `bgp-cmd-rib` names `show rib` only in its provider declaration (I-1); `sysrib` learns nothing of BGP |
| No duplicated functionality (extends existing, does not recreate) | Yes | The routing handler, keys, views and redirect move; none is rewritten |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Control-plane command answers only |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | The provider, its redirect and its kinds register from `init()` of `ze_bgp` packages |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes, to prove at review | No list outside BGP learns the name `bgp`: completion and help read the provider registry (child 1); `help_ai.go` is hand prose, converted |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Children 4, 5, 6, 11, 12, 13 and 14 land in one implementation commit: this child points `forwardRibRoutes` at `bgp-rib`'s hidden plugin command `request bgp rib query-routes`, which child 5 introduces in place of the plugin command `show bgp rib`, and deleting `show bgp rib` breaks every sender the siblings convert | `forwardRibRoutes` forwards by the plugin command name `show bgp rib`; no alias may keep both names (I-5); main session split of 2026-12-15 and its review of the same day | A commit between them forwards to a command that no longer exists, or leaves senders of a deleted path | The implementation steps of all seven; `show-rib-bgp-provider` | unvalidated |
| A-2 | Child 6, in the same commit, makes the `bmp` provider answer `show rib bmp` and converts every `show bgp rib \| limit protocol bmp` sender | Child 6's census | A sender of BMP's routes is left on a deleted path | Census grep over the shared commit | unvalidated |
| A-3 | The census of 2026-12-15 found every user | `git grep` | A sender stays red | AC-10 grep, `./le cli dispatch check` | unvalidated |
| A-4 | No registered `redistevents` protocol name or `show rib` shared view collides with BGP's extra views | Child 1 collision checks | Registration refused at start | `TestBGPProviderRegistered` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A converted line keeps `\| limit` after a view | Partition refusal in a converted test | Convert with every `\| limit` moved before the views |
| R-2 | `10` after `show rib bgp` given the `\| limit asn` fix | `TestBGPProviderLeftoverRedirect` | IP choices tried before `asn` (D-2): `ip-prefix-fragment` accepts `10` (`TestIPPrefixFragmentEdges`), so `show rib bgp 10` is fixed as `\| limit prefix 10`, while a number no IP form accepts, such as `65000`, is fixed as `\| limit asn 65000` |
| R-3 | The RIB counts of `show bgp` disappear because the canonical line is refused | `summary_test`, `show bgp \| summary` `.ci` | `TestFetchRIBSummaryShowRib` asserts the dispatched line and the counts |
| R-4 | A new kind collides with a name another package registered | `command.RegisterValueKind` panic at start | `TestBGPProviderRegistered` registers the C-1 kinds in a test binary that links every BGP kind |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | BGP route inspection on every surface, the RIB counts of `show bgp`, the AI help, and every sender the siblings convert |
| How is it reverted? | Standard revert of the commit shared with children 5, 6, 11, 12, 13, 14 |
| Who else touches this path? | Children 1, 2, 3 (registry, forwarding, `show rib`), 5 (rows), 6 (BMP), 11 to 14 (senders) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib bgp \| limit peer <peer> \| received` | -> | provider registration, hidden RPC, BGP routing | `test/plugin/show-rib-bgp-provider.ci` |
| `show bgp rib`, `show bgp rib rpf ...`, `show rib bgp \| sent`, `show rib bgp member-a` | -> | ordinary refusals, BGP's redirect | `test/ui/show-rib-bgp-deleted-spellings.ci` |
| forked `bgp-rib` and `bgp-adj-rib-in` | -> | the same answers | `test/plugin/show-rib-bgp-provider-forked.ci` |
| `show bgp \| summary` | -> | `fetchRIBSummary` on the canonical line | converted `show bgp` summary `.ci` tests and `TestFetchRIBSummaryShowRib` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show rib bgp`, `show rib \| limit protocol bgp`, `show rib bgp \| limit peer edge1 \| advertised` | The first two give identical JSON, BGP's received routes in the D-3 envelope; every line authorizes on its canonical form; the provider is registered once, by `bgp-cmd-rib`, with hidden RPC `request bgp rib provider-query` | None |
| AC-2 | `show rib bgp \| limit <key> <value>` for each of `peer`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `origin`, `rpki`, `stale`, and the shared `family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table`; one invalid value per key | Every key is declared on the `bgp` provider with its kind, and an invalid value is refused by that kind with a problem, a why and a fix before dispatch; `origin` takes `igp`, `egp`, `incomplete`; `rpki` takes `valid`, `invalid`, `not-found`; `stale` takes `gr`, `llgr`. Each key but `origin`, `rpki` and `stale` narrows BGP's rows as `show bgp rib` did; the narrowing of those three is `bgp-rib`'s, proven by child 5's filter tests; `\| limit table default` keeps every BGP row | None |
| AC-3 | `show rib bgp` with each view `\| received`, `\| advertised`, `\| sent-received`, `\| candidates`, `\| best`, `\| reason`, `\| adj-rib-in`, `\| pre-policy`, `\| status`, `\| summary`, `\| count`, `\| totals`, `\| histogram`, `\| graph`, and with the shared views `\| hidden`, `\| ecmp` | Each BGP view answers as its `show bgp rib` view did; `\| adj-rib-in` and `\| pre-policy` reach `bgp-adj-rib-in` as today; `\| hidden` answers the BGP rows with `hidden` true, each with its `hidden-reason`, and `\| ecmp` the selected BGP rows whose `ecmp-paths` is not null (row values: child 5); neither is refused | None |
| AC-4 | `show rib bgp \| sent` | The ordinary unknown-view refusal, naming no replacement (C-2 of the original, Ruling 2) | None |
| AC-5 | `show bgp rib`, `show bgp rib 192.0.2.0/24`, `show bgp rib \| best`, `show bgp rib rpf family ipv4/unicast address 192.0.2.1`, `show bgp <TAB>` | The ordinary refusal of an unknown child word after `show bgp`, naming no replacement; completion and help offer no `rib` after `show bgp`; no YANG node, registration, selector or child boundary names `show bgp rib` | A literal inside `TestShowBGPRibDeleted` and `show-rib-bgp-deleted-spellings` proving the refusal (umbrella D-5) |
| AC-6 | `show rib bgp member-a`, `show rib bgp 65000`, `show rib bgp ipv4/unicast`, `show rib bgp 65000:100`, `show rib bgp 10.1.1.1`, `show rib bgp 10.0.0.0/24`, `show rib bgp 10.`, `show rib bgp 10`, `show rib bgp 256.` | Each is refused as a leftover word, the fix read from BGP's redirect registered for the provider: `show rib bgp \| limit peer member-a`, `\| limit asn 65000`, `\| limit family ipv4/unicast`, `\| limit community 65000:100`, `\| limit longest-match 10.1.1.1`, `\| limit exact 10.0.0.0/24`, `\| limit prefix 10.`, `\| limit prefix 10` (the `ip-prefix-fragment` kind accepts `10` as the start of an IPv4 prefix, tried before `asn`, as the 2026-12-12 row names it), and for `256.` no key, the fix showing the IP forms; no redirect is registered for `show bgp rib`. A word naming a view of BGP's provider runs no view: `show rib bgp received` is refused with the one fix `show rib bgp \| received`, and the view runs only through the pipe (the 2026-12-09 rows: a view is never taken from two or more words) | None |
| AC-7 | `show bgp`, `show bgp peer`, `show bgp \| summary`, `show bgp peer \| limit family ipv4/unicast` with routes received; the same with `bgp-rib` absent | The RIB's counts (`routes-accepted`, the RIB entries, the table version) equal those `show rib bgp \| status` answers; `fetchRIBSummary` dispatches `show rib \| limit protocol bgp [\| limit peer <addrs>] [\| limit family <f>] \| status`; with `bgp-rib` absent the count keys are omitted, never written as zero | None |
| AC-8 | `help ai`, `show skill <name>` for each bundled skill naming BGP routes, the `meta/cmd` help tests | Every line names `show rib bgp ...` or `show rib rpf ...` with every `\| limit` before every view, no `\| sent`, and BMP's routes as `show rib bmp` | None |
| AC-9 | `bgp-rib` and `bgp-adj-rib-in` run forked | `show rib bgp` with each view of AC-3 answers the same JSON as internal | None |
| AC-10 | Every user of `show bgp rib` and `show bgp rib rpf` in this child's directories, and every `.ci` test, doc page and demo naming them as a command | Converted in this work; with children 11 to 14 in the same commit, `git grep 'show bgp rib'` finds no line outside the survivors | The AC-5 refusal literals; the survivors of umbrella AC-2 (`plan/release/features/spec-show-rib-0-umbrella.md`: history records, recordings, published captures and archived specs kept byte for byte); the D-3 files of child 13 (`spec-show-rib-13-bgp-tooling-senders`) and the replay literals of its AC-9 |
| AC-11 | A received BGP route on `show rib bgp \| json` | Its row follows the provider row contract (Design presentation): fourteen core keys, `protocol` `bgp`, `selected` true on BGP's best path and on each of its multipath siblings and false on every other received path (child 5 C-7), `table` `default`, `distance` `null`, `hidden` true with its `hidden-reason` on a path the decision process does not admit (child 5 C-4) and false with `null` otherwise, `ecmp-paths` an integer of at least 2 on every row of an equal-cost group and `null` on a single-path row, one row per equal-cost next hop, BGP path attributes under `attributes` | None |
| AC-12 | `show rib bgp \| limit covering 10.1.1.1`, `show rib bgp \| limit longer 10.0.0.0/8` | `covering` returns the BGP rows of every prefix containing the address, `longer` those of every prefix inside `10.0.0.0/8` (original AC-16 for this provider) | None |
| AC-13 | The readers of `best-peer` and of the old `show bgp rib` declarations in this child's directories: `internal/component/bgp/plugins/cmd/rib` (`fieldBestPeer`, the `\| best` columns and address fields, `rib_shape_test.go`, `rib_stage3_test.go`), `internal/component/bgp/plugins/cmd/peer/peer_shape_test.go`, `summary_test.go`, `internal/plugins/help/help_command_plugin_test.go` | Converted in the commit shared with child 5 to the provider's declarations and child 5's row (`routes`, `selected`, `attributes.peer`, `ecmp-paths`); `git grep` for `best-peer` and `best-path` in these directories finds nothing | None |
| AC-14 | `ze-rib-cmd.yang`, `bgp-cmd-rib`'s RPC registrations, `bgp-rib`'s `commandDecls`, a `show rib bgp` line in-process and forked | `request bgp rib provider-query` has exactly one YANG node (hidden, in `ze-rib-cmd.yang`) and one engine registration (`bgp-cmd-rib`, handler `forwardRibRoutes`), and no plugin declares it; `request bgp rib query-routes` has exactly one hidden command node and one plugin declaration (`bgp-rib`, child 5), and no engine registration; `forwardRibRoutes` forwards to `request bgp rib query-routes` and never to `request bgp rib provider-query`, so a `show rib bgp` line reaches each name once; no node or registration of `show bgp rib` or `show bgp rib rpf` remains (D-1) | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Inspects routes advertised to BGP peer `edge1` | `show rib bgp \| limit peer edge1 \| advertised` | `test/plugin/show-rib-bgp-provider.ci` |
| 2 | Reads route counts in `show bgp \| summary` | `fetchRIBSummary` -> `show rib \| limit protocol bgp \| status` | Converted `show bgp` summary tests |
| 3 | Mistypes `show rib bgp edge1` | Leftover-word refusal with fix `show rib bgp \| limit peer edge1` | `test/ui/show-rib-bgp-deleted-spellings.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestBGPProviderRegistered` | AC-1, AC-2, AC-3, AC-14: one `(show rib, bgp)` provider, its keys with kinds, views, families, hidden RPC `request bgp rib provider-query` registered once engine-side and hidden at its path; the three C-1 kinds registered once | |
| `TestProviderQueryForwardsToQueryRoutes` | AC-14: `forwardRibRoutes` forwards a non-Adj-RIB-In line to `request bgp rib query-routes`, the Adj-RIB-In views to the hidden `bgp-adj-rib-in` commands, and never to `request bgp rib provider-query` | |
| `TestBGPProviderLeftoverRedirect` | AC-6 | |
| `TestShowBGPRibDeleted` | AC-4, AC-5 | |
| `TestFetchRIBSummaryShowRib` | AC-7 | |
| `TestHelpAINamesShowRib` | AC-8 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `\| limit asn` (kind `as-number`, unchanged) | 0-4294967295 | 4294967295 | -1 | 4294967296 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-bgp-provider` | `test/plugin/` | AC-1, AC-2, AC-3, AC-11, AC-12, story 1 | |
| `show-rib-bgp-provider-forked` | `test/plugin/` | AC-9 | |
| `show-rib-bgp-deleted-spellings` | `test/ui/` | AC-4, AC-5, AC-6, story 3 | |
| Converted tests naming `show bgp rib` | existing locations | AC-7, AC-10, story 2 | |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes. The interop checkers that send `show bgp rib` are converted by child 13.

## Subsystems changed
- `internal/component/bgp/plugins/cmd/rib` - the `bgp` provider and its engine-side hidden RPC `request bgp rib provider-query`, whose `forwardRibRoutes` forwards to `bgp-rib`'s `request bgp rib query-routes`; the hidden YANG nodes of both names; deletion of `show bgp rib`, `show bgp rib rpf`, `| sent`, their YANG, selector and child boundary; tests and comments
- `internal/component/bgp/plugins/cmd/peer` - `ribStatusLine` and `fetchRIBSummary` on the canonical `show rib` line; tests and comments
- `internal/component/bgp/plugin` - BGP's leftover-word redirect registered for the provider instead of `show bgp rib`; the kinds of `origin`, `rpki`, `stale` (C-1); tests and comments
- `internal/plugins/help` - `help ai` prose and examples; tests
- `internal/plugins/skills` - skill bundle data naming the command; tests
- `internal/plugins/meta/cmd` - help tests naming the command

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `ze-rib-cmd.yang`: delete `show bgp rib`, `show bgp rib rpf`; add, with `ze:hidden`, the node of the engine-side `request bgp rib provider-query` and the command node of `bgp-rib`'s `request bgp rib query-routes` (D-1, child 5 C-1); `bgp-rib`'s `ze-rib-api.yang` is child 5's |
| YANG validation constraints | N-A | No config leaf |
| YANG custom validators | N-A | No config leaf |
| CLI commands/flags | Yes | `show rib bgp` (through child 1), deleted `show bgp rib` |
| CLI grammar (keyword before value) | Yes | `./le cli grammar` |
| Editor autocomplete | Yes | BGP keys, their enumerable kinds and views offered after `show rib bgp` (child 1 reads the provider) |
| Functional test for new RPC/API | Yes | Functional Tests |
| Pipe completeness | Yes | Every BGP view through the pipe chain |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | None |
| Doctor code per problem class | N-A | No new problem class |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | The BGP RIB feature page, found with `./le feature report` |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `website/data/command-equivalents.json`, every `docs/guide` page naming `show bgp rib` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`: RIB commands and the rows of "Documents departed from" |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/cli.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | Yes | `website/data/command-equivalents.json` |
| 12 | Internal architecture changed? | Yes | `internal/component/bgp/plugins/cmd/README.md` (`rib` package line), `docs/architecture/cli/command-completion.md` 2026-12-10 example |
| 13 | Route metadata keys added/changed? | No | Child 5 |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/features/plugins.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors spec plan/release/features/spec-show-rib-4-bgp-commands.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Every example of `show bgp rib`, converted by script |

## Design presentation

### What changes
- **`bgp` provider:** `bgp-cmd-rib` registers BGP's keys, views, families and hidden engine-side RPC `request bgp rib provider-query` on `show rib`; `show rib bgp` is BGP's table, answered by `bgp-rib`'s `request bgp rib query-routes` (child 5) or by `bgp-adj-rib-in`.
- **Deleted:** `show bgp rib`, `show bgp rib rpf`, `| sent`, with the ordinary refusal.
- **New keys:** `| limit origin`, `| limit rpki`, `| limit stale`, declared here with their kinds and implemented by child 5 (C-1).
- **Leftover words:** BGP's redirect, registered for the provider.
- **Users converted here:** `fetchRIBSummary`, the AI help, the skill bundles, the meta tests, and the tests, docs and demos of the command; the rest in children 11 to 14, same commit.

### Before and after

| Operator intent | Before | After |
|-----------------|--------|-------|
| BGP received routes from peer `edge1` | `show bgp rib \| limit peer edge1` | `show rib bgp \| limit peer edge1` |
| BGP advertised routes to `edge1` | `show bgp rib \| limit peer edge1 \| advertised` (or `\| sent`) | `show rib bgp \| limit peer edge1 \| advertised` |
| BGP status for IPv4 unicast | `show bgp rib \| limit family ipv4/unicast \| status` | `show rib bgp \| limit family ipv4/unicast \| status` |
| BGP routes with origin IGP and RPKI invalid | `show bgp rib \| where ...` over attributes | `show rib bgp \| limit origin igp \| limit rpki invalid` |
| Loc-RIB RPF lookup | `show bgp rib rpf family ipv4/unicast address 192.0.2.1` | `show rib rpf family ipv4/unicast address 192.0.2.1` |
| A mistyped peer word | `show bgp rib edge1` (fix `show bgp rib \| limit peer edge1`) | `show rib bgp edge1` (fix `show rib bgp \| limit peer edge1`) |

Every "Before" spelling gets Ze's ordinary refusal afterwards, naming no replacement (Ruling 2).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Register the provider in `bgp-rib`, its hidden RPC served there | The routing between `bgp-rib` and `bgp-adj-rib-in` (the `\| adj-rib-in` and `\| pre-policy` views) lives in `bgp-cmd-rib`; moving it would rewrite it, not move it |
| Keep `show bgp rib` beside `show rib bgp` until every sender moves | Two spellings of one answer (`ai/rules/no-layering.md`, umbrella I-5); the senders move in the same commit instead (A-1) |
| Keep BGP's redirect order as is (`asn` first) for `show rib bgp` | A word both kinds accept, an asdot AS number such as `1.10` that is also the start of an IPv4 prefix, would get the `\| limit asn` fix, against the IP-first 2026-12-12 row (D-2) |
| Refuse `\| hidden` and `\| ecmp` on `show rib bgp`, as BGP holding no such mark | BGP does hold them: a stored path the decision process does not admit is a hidden row with its reason (child 5 C-4), and each member of an equal-cost selection is a selected row counted in `ecmp-paths` (child 5 C-7, child 3 E-1); a refusal would hide data the rows carry |
| Drop `origin`, `rpki`, `stale` and keep `\| where` | The approved AC-3 lists them; the main session chose enumerated kinds (C-1) |

### Decisions of this child

| ID | Decision | Reason |
|----|----------|--------|
| D-1 | Two hidden commands with distinct names, each part of each with one owner, so no name is registered twice and no forward reaches its own caller. (a) `request bgp rib provider-query` is the `bgp` provider's hidden RPC: an engine-side `RPCRegistration` of `bgp-cmd-rib` (this child) whose handler is today's `forwardRibRoutes`, replacing the registration of `show bgp rib`; its node (hidden by `ze:hidden`, no leaf, the pipe stages as its input) is written by this child in `ze-rib-cmd.yang`; no plugin declares it. Child 2's provider dispatch resolves it through the dispatcher's normal lookup, engine-side `RegisterRPCs` handlers first, then plugin commands, so the line reaches `forwardRibRoutes` in the engine. (b) The handler sends `\| adj-rib-in`, `\| pre-policy` and their `\| status` to the hidden `bgp-adj-rib-in` commands as today, and every other line by `ForwardToPlugin` to `bgp-rib`'s plugin command `request bgp rib query-routes`. (c) `request bgp rib query-routes` is declared in `bgp-rib`'s `commandDecls` and answered by `showPipeline` (child 5) alone: no engine registration carries it, and `bgp-cmd-rib` declares no plugin command. Its hidden command node sits in `ze-rib-cmd.yang` beside the nodes of the hidden `bgp-adj-rib-in` commands, written by this child (child 5 C-1); its `rpc` in `ze-rib-api.yang` is child 5's. The `bmp` provider (child 6) names a hidden RPC of its own, and where it reaches `bgp-rib` it calls `request bgp rib query-routes` | The dispatcher finds the engine handler by the first name and `ForwardToPlugin` finds the plugin command by the second, so neither lookup can land back on `forwardRibRoutes`, which one shared name would allow once the engine handler is looked up first. It is the proxy pattern `bgp-cmd-rib` already uses for the hidden `bgp-adj-rib-in` commands, an engine handler forwarding to a plugin command of another name; the routing between two plugins stays in one place |
| D-2 | BGP's redirect for the provider tries the IP choices of `show rib`'s selector first (`longest-match`, `exact`, `prefix`), then BGP's order: `asn`, `family`, `community`, a mistyped IP form (no key), `peer`. A word naming a view of BGP's provider (`show rib bgp received`) runs no view and is refused with the one fix `show rib bgp \| received` | A word after `show rib bgp` was not consumed by the selector, so a valid IP form reaches the redirect, and the IP-first rule of the 2026-12-12 row gives it its IP fix even when another kind also accepts it: `10`, which that row names as a prefix start, gets `\| limit prefix 10`, not `\| limit asn 10`, and so does an asdot AS number such as `1.10`; a number no IP form accepts, such as `65000`, gets `\| limit asn 65000` |
| D-3 | Code senders send the canonical `show rib \| limit protocol bgp ...`; operator texts, docs and tests show `show rib bgp ...`; every `\| limit` comes before every view | Authorization judges the canonical line (umbrella D-8); the 2026-12-12 row |
| D-4 | `\| hidden` and `\| ecmp`, shared views of `show rib` (child 3), answer on `show rib bgp` over BGP's rows and are not refused: `\| hidden` gives the rows with `hidden` true, `\| ecmp` the selected rows whose `ecmp-paths` is not null | BGP's rows carry both marks: `hidden` with `hidden-reason` for every exclusion child 5 C-4 names, and, on the winner and each multipath sibling, `selected` true with `ecmp-paths` the member count (child 5 C-7; child 3 E-1), so `\| ecmp` finds every member |

### Provider row contract (producer: child 5; rules: child 3 E-1..E-5)

| Core key | BGP row value |
|----------|---------------|
| `prefix`, `family` | The route's prefix; the canonical family (E-4) |
| `protocol` | `bgp` |
| `selected` | On a received or candidate row, true on every member path of BGP's selection: the path the decision process ranked first and each multipath sibling, `attributes.best` telling the winner from its siblings (E-2; child 5 C-7, AC-4); on an advertised row, the row's recorded Adj-RIB-Out selection (`ribOutEntry.Selected`, child 5) |
| `next-hop`, `metric`, `age` | The value BGP holds for the path (`metric` the MED, `age` the route's age), else `null` (E-1); one row per equal-cost next hop |
| `ecmp-paths` | An integer of at least 2, the size of the equal-cost group, on every row of that group; `null` on a single-path row, never 0, 1 or a list; per-member facts (multipath peer and the like) under `attributes` (child 5, child 3 E-1) |
| `interface`, `route-type` | `null`: BGP holds none |
| `distance` | `null`: the Loc-RIB discards a producer's protocol distance and assigns its own, which bare `show rib` reports |
| `table` | `default` (E-3) |
| `hidden`, `hidden-reason` | `true` with one `hidden-reason` on a stored path the decision process does not admit, for every exclusion child 5 C-4 names: `import-policy-denied`, `srv6-sid-invalid` and `next-hop-self` (from `candidateAdmittedWithSelf`), `validation-ineligible` (from the receive gate's `validationEligible`), `next-hop-unresolvable` and `srv6-sid-unresolvable` (from forwarding admission); `false` and `null` otherwise |
| `attributes` | BGP path attributes, nested, with the peer and the stale marks (child 5); no `best-peer` and no `best-path` envelope remain |

### Choices for Thomas

None open. Decided by the main session on 2026-12-15:

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The original AC-3 adds BGP keys `origin`, `rpki`, `stale` that `show bgp rib` lacks today, without naming their value kinds | (a) enumerated kinds registered by BGP. (b) drop the three keys and keep `\| where` | (a): `origin` takes `igp`, `egp`, `incomplete` (RFC 4271 ORIGIN); `rpki` takes `valid`, `invalid`, `not-found` (RFC 6811 validation states); `stale` takes `gr`, `llgr`. This child declares the three keys on the `bgp` provider and registers their kinds in `internal/component/bgp/plugin`; child 5 implements the narrowing each one applies in `bgp-rib`'s pipeline, with its own acceptance criteria and tests |
| C-2 | Comments and test literals in packages that never dispatch `show bgp rib` | (a) scripted rename to a living path. (b) add them to umbrella AC-2's survivors | (a), carried by child 14: a comment naming a deleted command is stale |

### Documents departed from

| Page, row | Departure |
|-----------|-----------|
| `docs/architecture/api/commands.md` rows naming `show bgp rib` (umbrella "Documents departed from", the rows for child 4) | The rules hold; their `show bgp rib` examples are reworded to `show rib bgp` in this work (umbrella D-7) |

## Implementation Steps

1. **Phase: provider** -- register `request bgp rib provider-query` (handler `forwardRibRoutes`, forwarding to `request bgp rib query-routes`) and `(show rib, bgp)` with keys, kinds (C-1), views, families and that hidden RPC; move the redirect.
   - Tests: `TestBGPProviderRegistered`, `TestProviderQueryForwardsToQueryRoutes`, `TestBGPProviderLeftoverRedirect`
2. **Phase: delete** -- delete `show bgp rib`, `show bgp rib rpf`, `| sent`, their YANG, selector and child boundary; convert `ribStatusLine`. In one commit with children 5, 6, 11, 12, 13, 14 (A-1).
   - Tests: `TestShowBGPRibDeleted`, `TestFetchRIBSummaryShowRib`, `show-rib-bgp-provider`, `show-rib-bgp-deleted-spellings`, `show-rib-bgp-provider-forked`
3. **Phase: convert users** -- `help_ai.go`, the skill bundles, the meta tests; scripted rename over the `.ci` tests, docs, demos and the website posts under `website/changes` and `website/blog` that name `show bgp rib` (27 files on 2026-12-15; website pages are not history records, `ai/META-DECISIONS.md`), with the same map and every `\| limit` before every view; edit the pages of the Documentation Update Checklist.
   - Tests: `TestHelpAINamesShowRib`; verify with the AC-10 grep, `./le cli dispatch check`, `./le cli catalog check`, `./le cli grammar`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-14 each at file:line |
| Correctness | Every BGP view answers as before; counts omitted, never zero, when absent |
| Naming | `request bgp rib provider-query` registered engine-side by this child alone; `request bgp rib query-routes` declared by `bgp-rib` (child 5) alone; `forwardRibRoutes` forwards to the second, never the first |
| Data flow | Provider reached only through the dispatcher |
| Operator errors | Every fix names a living spelling (I-6) |
| Rule: no-layering | No alias from `show bgp rib` (I-5) |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `show rib bgp` answers | `show-rib-bgp-provider` |
| No `show bgp rib` | AC-10 grep, `TestShowBGPRibDeleted` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | Canonical-line authorization (child 2); the hidden RPC refused when typed (child 2) |
| Input validation | Every key validated by its kind before dispatch; the C-1 kinds accept only their listed words |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior; if misunderstood -> RESEARCH |
| A decision of the umbrella does not fit | DESIGN of the umbrella |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Keeping `forwardRibRoutes` as the provider's handler moves one name, not the routing logic.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Provider in `bgp-cmd-rib` | Provider in `bgp-rib` | The routing between `bgp-rib` and `bgp-adj-rib-in` lives in `bgp-cmd-rib` |
| Split the senders into children 11 to 14, one commit | One spec carrying every sender directory | Its gated reading was about 2 MB (main session, 2026-12-15) |

## Known Limitations
- BGP routes appear on bare `show rib` only as the best CIDR path BGP offered the Loc-RIB; `show rib bgp` is BGP's full table.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-14 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/bgp/plugins/cmd/rib/`, `./le test unit pkg path ./internal/component/bgp/plugins/cmd/peer/`, `./le test unit pkg path ./internal/component/bgp/plugin/`, `./le test unit pkg path ./internal/plugins/help/`, `./le test unit pkg path ./internal/plugins/skills/`, `./le test unit pkg path ./internal/plugins/meta/cmd/`, `./le test functional plugin`, `./le test functional ui`, `./le cli dispatch check`, `./le cli catalog check`, `./le cli grammar`
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit:** the main session commits the set; this child's implementation commit is shared with children 5, 6, 11, 12, 13, 14
