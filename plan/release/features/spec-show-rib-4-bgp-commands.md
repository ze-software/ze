# Spec: show-rib-4-bgp-commands

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-1-command-providers` (provider registry, partition merging, leftover-word refusal reading registered redirects), `spec-show-rib-2-plugin-declaration` (Stage 1 provider declaration, canonical-line authorization, forwarding to the hidden RPC), `spec-show-rib-3-sysrib` (shared keys, views, selector and envelope rules E-1..E-5 of `show rib`, `show rib rpf`, and the registered leftover-word redirect of its C-3 that this child moves). Lands in one implementation commit with `spec-show-rib-5-bgp-rib`, `spec-show-rib-6-bmp` (its `bmp` provider answers `show rib bmp`, and its senders leave `show bgp rib \| limit protocol bmp`, in the commit that deletes `show bgp rib`, today the only path to BMP's routes), `spec-show-rib-11-bgp-received`, `spec-show-rib-12-bgp-product-senders`, `spec-show-rib-13-bgp-tooling-senders` and `spec-show-rib-14-bgp-example-rename` (A-1, A-2). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | 3 of 3 (closure ready) |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-18 |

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
- [ ] `spec-show-rib-3-sysrib` - "Envelope rules" E-1..E-5 and Choice C-3.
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
| Registered leftover-word redirect | Child 3 C-3 (`internal/component/bgp/plugin`, from `ribWordBelongs`), read by child 1's refusal | Names the `\| limit` key a leftover word after `show bgp rib` most likely meant | Moved: declared by `cmd/rib` on the `bgp` provider of `show rib` (`ribProviderRedirect`, `show_rib_provider.go`), with the IP choices of `show rib`'s selector tried first (D-2); `internal/component/bgp/plugin` keeps only the value kinds the redirect names; the `show bgp rib` registration is deleted |
| BGP route counts in `show bgp` | `internal/component/bgp/plugins/cmd/peer/summary.go` `ribStatusLine`, `fetchRIBSummary` | Dispatches `show bgp rib \| status` and omits the counts when it cannot answer | Converted: `ribStatusLine` builds `show rib \| limit protocol bgp ...`; the omission on failure is kept |
| Value kinds | `internal/component/bgp/plugin/register_limit_value_kinds.go`, `register_rib_value_kinds.go` | BGP's keys name their kinds by string; `command.RegisterValueKind` panics on a second registration | Extended: three enumerated kinds for `origin`, `rpki`, `stale` (C-1), registered once in `internal/component/bgp/plugin` |
| Pipe partition | `internal/component/command/pipe_partition.go` `pipePartition`, `partitionPipeChainWith`; `internal/component/command/provider_merge.go` `readLineOperations`; `docs/architecture/cli/output-and-pipes.md`, "One command for many protocols: protocol providers" | Splits a line into the stages the command (or the selected provider) takes and the residual chain run over the answer; `readLineOperations` reads the merged key and view set of the line. Before 2026-12-17 every renderer, the residual `\| resolve`/`\| origin` binding, the residual admission and Tab read `show rib`'s declarations even on a line that selects a provider | Extended: `pipePartition.renderCommand()` names the hidden command of the selected provider (the command part on any other line), `renderStyle()` builds the table style from it, and `partitionPipeChainWith` re-binds the residual `\| resolve` and `\| origin` to its address fields; every rendering, admission and completion site reads that one path, with no fallback to `show rib`'s declarations, so BGP's column orders, table cells and address fields are declared once on `request bgp rib provider-query` (`registerProviderAnswer`) and read on the line |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | The provider's hidden RPC `request bgp rib provider-query` is an engine-side handler reached through the dispatcher's lookup (child 2), and it reaches `bgp-rib` and `bgp-adj-rib-in` through `ForwardToPlugin` (DirectBridge internal, RPC forked) as `show bgp rib` does today; AC-9 proves forked and internal alike |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Adding a command to one interface by hand is the defect." | agrees | No interface learns `show rib bgp` by hand: every surface reaches it through the registry; hand-written example strings are converted, not added |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "A compile tag is a boundary, and code MUST NOT reach across it." | agrees | The provider and its kinds register from `ze_bgp` packages' `init()`; a build without `ze_bgp` has no `bgp` provider and `show rib bgp` is refused by the `route-protocol` kind (child 3, AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` (primary design document) | "The pipe wins: a command path names the subject and stops" | agrees | BGP's table is the subject `show rib` scoped by `\| limit protocol bgp`; its scopes and presentations stay views; `show bgp rib` is deleted |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it" | agrees | Provider dispatch is the row's own decision, and `bgp` is one provider registered under it, by the plugin that owns the protocol. The row asks every provider to answer with the command's data format. This child declares BGP's views and answers none of them; child 5 owns what each one answers and states it against the generic's. Two do not have that format today: `\| totals` answers `prefix-count` and `path-count` (`countRouteDestinations`) and `\| histogram` a map by family (`histogramTerminal`). Child 5 converts both to `show rib`'s rows (`ribrows.Totals`, `ribrows.Histogram`) in the commit it shares with this child, so neither view ever answers a `show rib` line in BGP's own format. BGP's `\| count`, `\| status` and `\| summary` stay in the generic's format (`\| count` the count object, `\| summary` one flat object of scalars, `\| status` one object of top-level status scalars with per-peer rows in lists beneath, child 5 C-12) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | No graceful-restart or storage change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Record and nested-list layout is unchanged; AC-15 only makes provider-line rendering read the selected provider's hidden command declarations (column orders and table cells), so the envelope's counters still render above `routes` (child 3) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Superseded for the peers by the 2026-12-14 rows; this child changes no peer view, and `RegisterChildBoundary` on `show bgp` keeps confining its pipes once `show bgp rib` is gone |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Each operational subject owns one rich, logically nested data tree" | agrees | BGP's table joins the one routing-table subject `show rib` instead of a second subject under `show bgp`; heavy BGP tables stay behind `\| limit protocol bgp`, never in bare `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | Every keyed narrowing, the C-1 keys included, is `\| limit <key> <value>`; no single-key pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | Horizontal auto-fit, transposition and vertical block layout are unchanged; AC-15 only makes provider-line rendering read the selected provider's hidden command declarations (column orders and table cells) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | BGP's answers stay lists of rows; the status rows `fetchRIBSummary` reads keep `address`, `owner`, `peer` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | No peer-row field changes; only the line that fetches the RIB's counts |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Uniform route payload shape and pipe lookup" | agrees | This child keeps what it relies on: BGP's path attributes nested under `attributes` (provider row contract), reachable by nested pipe lookup. The departure from the row's separation of route facts from path attributes (BGP's route metadata moving under `attributes`) is child 5's, its C-2 (Option A, Thomas 2026-12-15), not this child's; once `show bgp rib` is deleted the row's `show bgp rib` and `show bgp rib best` examples become outdated, and their rewording is put to Thomas through `decision-change`: a decision row changes only with his words, never in this work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Every command that has `\| limit` keys declares one default selector" | agrees | `show bgp rib`'s selector is deleted with it; `show rib` declares the one selector (child 3); the provider declares none, being reached through that selector's `protocol` choice |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "When the one word typed after a command names a view that command registers" | agrees | The row takes a view from the one word typed after a command, never from two or more; after `show rib bgp` the word is the second, so a word naming a view of BGP's provider runs no view: `show rib bgp received` is refused with the one fix `show rib bgp \| received`, and the view runs only through the pipe (AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "A word left over after a command's declared grammar" | agrees | A leftover word after `show rib bgp` is refused with a problem, a why and the fix BGP's registered redirect names (AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Every key of BGP's provider declares its kind, the C-1 keys included; once `show bgp rib` is deleted the row's example `protocol` on `show bgp rib` becomes outdated, and its rewording is put to Thomas through `decision-change`, never made in this work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | `show rib bgp \| limit family ipv4` is refused by the `address-family` kind and Tab offers the registered names; once `show bgp rib` is deleted the row's `show bgp rib` example becomes outdated, and its rewording is put to Thomas through `decision-change`, never made in this work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | `show bgp rib`, `show bgp rib rpf` and `\| sent` are deleted with the ordinary refusal, and no help, message or prose of a page names them (AC-4, AC-5, AC-10). Eight decision rows, seven on this page and one on `command-completion.md`, still show `show bgp rib` after this work: a decision row changes only with Thomas's words, so their rewording is put to him through `decision-change`, and AC-10 lists them until he has answered. The news fragment that announces the change names the old spellings once, as what it replaces |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No BGP view is named `rpf` or `nexthop`, `show rib`'s children; child 1 refuses such a clash for providers |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "A configured object whose name is the word of a child command" | agrees | The rule is unchanged; once `show bgp rib` is deleted `rib` is no child word of `show bgp`, which selects no peer (2026-12-14), so a peer named `rib` draws no warning; the row's `show bgp rib` example becomes outdated, and its rewording with a living child word is put to Thomas through `decision-change`, never made in this work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | The IP-first selector moves to `show rib` (child 3, which agrees with the row too: the row itself records a registered protocol as `show rib`'s 4th choice); after `show rib bgp`, BGP's redirect tries the IP forms first (D-2) and keeps the `\| limit peer` and `\| limit asn` fixes; `\| limit asn` stays a key, never a default |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "`\| limit` is pre-processing" | agrees | BGP's provider keeps refusing a `\| limit` after an answer-replacing view with the reordered line; `fetchRIBSummary` and every converted line put `\| limit` first; the row's `show bgp rib` examples become outdated, and their rewording is put to Thomas through `decision-change`, never made in this work |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "The BGP peers are their own subject, `show bgp peer`" | agrees | The row leaves `show bgp rib` to the move to `show rib`, which this child makes; no peer word after `show bgp` is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "`show bgp peer` answers the peer rows themselves" | agrees | The peer rows keep their RIB counts through `fetchRIBSummary`; no field is renamed |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "`show bgp \| summary` answers the BGP summary" | agrees | The RIB entries and the table version of the speaker header still come from `fetchRIBSummary`, now on the canonical `show rib` line (AC-7) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | The RIB's `routes-accepted` still reaches the cell through `fetchRIBSummary` (AC-7) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/peer` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No history change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd/rib` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected" | agrees | Every key this child declares on `request bgp rib provider-query` is lowercase kebab-case: the fourteen core keys, the status columns (`routes-in`, `stale-routes`, `route-counts-by-owner`, ...), the address fields `address`, `peer`, `next-hop` and the cells of AC-15; `as-path`, `med` and `gr-state` keep the protocol acronyms AS, MED and GR. `\| table` heads each column, a cell showing an attribute's `value` child included, by its key, and the provider declares no display-only heading |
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
| `docs/architecture/cli/output-and-pipes.md` | One command for many protocols: protocol providers | `internal/component/command` (`pipe_partition.go`, `completer.go`) | "The answer is the provider's, so it renders by the declarations of the provider's hidden command, never by the command's: its shape, column orders, table cells and address fields." | agrees | AC-15 implements and updates this section: `pipePartition.renderCommand()` resolves to the selected provider's hidden command with no fallback to `show rib`'s declarations for rendering, table cells, residual `\| resolve`/`\| origin` binding and admission, and Tab column/generic completion; BGP declares its shape, column orders, address fields and table cells once on `request bgp rib provider-query` |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/command` (`completer.go`, `pipe_partition.go`) | "A keyed `\| limit` key that declares a value check completes its value from that declaration" | agrees | Every `\| limit` key of BGP's provider (including C-1's `origin`, `rpki`, `stale`, and `family` narrowed to BGP's supported families) completes from its registered `ValueKind.Enumerate`, with no hardcoded value list or command name in the completer; AC-15 completes columns and generics from the selected provider's hidden command; once `show bgp rib` is deleted the row's `show bgp rib` example becomes outdated and its rewording is put to Thomas through `decision-change`, never made in this work |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | No YANG cache change; `ze-rib-cmd.yang` edits regenerate the cache normally |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | No generated YANG cache tracked; only `ze-rib-cmd.yang` source changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "The interactive CLI and config editor follow shell key conventions" | agrees | No interactive key-handling change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration" | agrees | No config leaf added; BGP's hidden provider command nodes live in BGP's own `ze-rib-cmd.yang`, gated under `ze_bgp` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD config change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD config change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No config-session adoption change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "The adoption offer is by identity (account and origin)" | agrees | No config-session adoption change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "Adopting requires the `config set` permission" | agrees | No config-session adoption change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No config-session adoption change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "The config editor's session verbs are verb first: `show sessions`" | agrees | No config-editor session command change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "The allow and deny source lists of a service are checked by the service itself" | agrees | No service source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard or firewall change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No policy address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | No policy or firewall commit validation change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | No address-list syntax change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "A deny, drop or reject rule whose own address list is the literal `[ none ]`" | agrees | No policy or firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "a deny, drop or reject rule that names an address group holding `none` is accepted and blocks nobody" | agrees | No policy or firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "Every named definition a config references by `@name` lives under `policy`" | agrees | No policy definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "An address group names each source of its members by the form of its entries" | agrees | No policy address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "A list may name a defined empty group alongside other members" | agrees | No policy address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No policy group naming change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "Mixed-family groups with usable members remain valid" | agrees | No firewall or policy family-check change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No service access-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "Equal-length matches on both service lists deny access" | agrees | No service access-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "A management access change that would lock out the committing session" | agrees | No management-access commit change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No policy startup pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "Investigate chained set lookups and XFRM marks before setting any expansion limit" | agrees | No IPsec or XFRM change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No policy address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No policy address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No policy address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No policy address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | anchored to `internal/component/command` (`argvalue.go`, `local.go`, `local_data.go`) | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | No policy or nf_tables change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/command` (`grammar/checker.go`, `verbs.go`) | "The token-position rule for operational commands stays unchanged" | agrees | Operational token-position rules stay unchanged; `show rib` stays object-rooted with protocol and family as `\| limit` keys, and no `show bgp family` or positional AFI subcommand is added |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/command` (`grammar/checker.go`, `verbs.go`) | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`" | agrees | No EPE or link-state exporter config path change |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/component/command` (`pipe.go`, `tail_judgment.go`) | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite or kernel capability change |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/component/command` (`pipe.go`, `tail_judgment.go`) | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No ExaBGP 4.2 comparison change |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `internal/component/command` (`pipe.go`, `tail_judgment.go`) | "Repair the scoped VPN helper startup race in spec #4" | agrees | No VPN helper or interop change |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `internal/component/command` (`pipe_stream.go`, `registry/registry.go`) | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured" | agrees | No Looking Glass auth change |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `internal/component/command` (`pipe_stream.go`, `registry/registry.go`) | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs" | agrees | No web or Looking Glass auth change |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `internal/component/command` (`pipe_stream.go`, `registry/registry.go`) | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No Looking Glass API auth change |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `internal/component/command` (`pipe_stream.go`, `registry/registry.go`) | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | No Looking Glass RBAC change; `show rib bgp` authorizes on its canonical line (child 2) |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `internal/component/command` (`pipe_stream.go`, `registry/registry.go`) | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode" | agrees | No web or Looking Glass login redirect change |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `internal/component/command` (`pipe_stream.go`, `registry/registry.go`) | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No authentication mode or config leaf change |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `internal/component/command` (`pipe_stream.go`, `registry/registry.go`) | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No Looking Glass TLS or auth change |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `internal/component/command` (`pipe_stream.go`, `registry/registry.go`) | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No RFC 8522 API transport change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` (`registry/flags.go`) | "An install of Ze that is not a package lives under /usr/local" | agrees | No install layout change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` (`registry/flags.go`) | "The launcher runs the latest installed version, unless an environment variable set in the shell" | agrees | No launcher version-selection change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` (`registry/flags.go`) | "The systemd unit that ze install systemd writes runs the launcher" | agrees | No systemd unit change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` (`registry/flags.go`) | "Old versions are kept: installing a version removes no other" | agrees | No install or uninstall change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` (`registry/flags.go`) | "The version commands take the spelling the CLI grammar requires" | agrees | No version command change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` (`registry/flags.go`) | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed" | agrees | No tarball or installer change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` (`registry/flags.go`) | "Ze does not require root to run. It runs as the ze user" | agrees | No privilege or install-ownership change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` (`registry/flags.go`) | "A first-release version directory holds ze alone" | agrees | No release packaging or VPP change |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command` (`registry/flags.go`) | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | No systemd unit or kernel-module loading change |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `internal/component/command` (`tail_judgment.go`) | "Start interfaces first, then configured SSH independently of BGP, then routing protocols in routing priority order" | agrees | No startup or config-apply ordering change |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `internal/component/command` (`tail_judgment.go`) | "Start eligible routing protocols in ascending order of configured `rib distance`" | agrees | No startup or config-apply ordering change |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `internal/component/command` (`tail_judgment.go`) | "Start configured SSH without waiting for VPP firewall programming" | agrees | No SSH startup or VPP firewall change |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `internal/component/command` (`tail_judgment.go`) | "Stagger eligible routing protocol starts by one second" | agrees | No protocol stagger change |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `internal/component/command` (`tail_judgment.go`) | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recovery and live commits" | agrees | No config-apply ordering change |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `internal/component/command` (`tail_judgment.go`) | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | No BGP config-apply ordering change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line on any command surface: `show rib bgp`, `show rib bgp | limit peer edge1 | advertised`, `show rib | limit protocol bgp | limit family ipv4/unicast | status`, `show rib bgp member-a`.
- `fetchRIBSummary`, building the RIB counts of `show bgp`, `show bgp peer` and `show bgp | summary`.

### Transformation Path
1. **Registration.** `bgp-cmd-rib`'s `init()` registers the engine-side RPC `request bgp rib provider-query` (handler: today's `forwardRibRoutes`, node hidden in `ze-rib-cmd.yang`) and the provider `(show rib, bgp)` naming it as its hidden RPC; extra keys `peer`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `origin`, `rpki`, `stale` with their kinds; extra views `received`, `advertised`, `sent-received`, `candidates`, `reason`, `adj-rib-in`, `pre-policy`, `graph` and pipes `first`, `last`, `match`, `depth`, `recursive`, `cidr-only`; supported families: every family BGP registers; and BGP's leftover-word redirect, declared on the provider itself (`ribProviderRedirect`, `show_rib_provider.go`). `internal/component/bgp/plugin` only registers the value kinds the provider's keys and redirect name (the kinds of C-1, `mistyped-ip-form` and the RIB kinds).
2. **Tail judgment and partition** (child 1). `show rib bgp` becomes `show rib | limit protocol bgp`; BGP's keys and views merge into `show rib`'s shared set; a leftover word is refused with the key BGP's redirect names.
3. **Authorization and provider dispatch** (child 2). On the canonical line; then the dispatcher resolves `request bgp rib provider-query` through its normal lookup, engine-side `RegisterRPCs` handlers first, then plugin commands, so it reaches `forwardRibRoutes` in the engine.
4. **BGP routing** (this child). The handler validates the stages as today and forwards `| adj-rib-in`, `| pre-policy` and their `| status` to the hidden `bgp-adj-rib-in` commands, and every other line, `| hidden` and `| ecmp` included, by `ForwardToPlugin` to `bgp-rib`'s plugin command `request bgp rib query-routes` (child 5); `ForwardToPlugin` looks the name up among the plugins' commands, so the engine proxy of that name (C-3) is never on this path.
5. **Answer** (child 5). The D-3 envelope with BGP's rows (provider row contract below).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine -> `bgp-cmd-rib` hidden RPC `request bgp rib provider-query` | Provider dispatch (child 2), engine-side handler found first | Yes (`test/plugin/show-rib-bgp-provider.ci`, `TestBGPProviderRegistered`) |
| `bgp-cmd-rib` -> `bgp-rib` (`request bgp rib query-routes`), `bgp-adj-rib-in` | `ForwardToPlugin` to hidden plugin commands, internal or forked | Yes (`test/plugin/show-rib-bgp-provider.ci`, `test/plugin/show-rib-bgp-provider-forked.ci`, `TestProviderQueryForwardsToQueryRoutes`) |
| `cmd/peer` -> dispatcher | `fetchRIBSummary` dispatching the canonical line | Yes (`TestFetchRIBSummaryShowRib`, converted `show bgp` summary `.ci` tests) |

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
| Hidden plugin command `request bgp rib query-routes` | writer | `internal/component/bgp/plugins/rib` `commandDecls`, `showPipeline` (child 5); its hidden command node in `ze-rib-cmd.yang` (this child, child 5 C-1) | Replaces the plugin command `show bgp rib` | Declared and answered by `bgp-rib` alone; its hidden node is served by an engine proxy of the same name in `bgp-cmd-rib` (C-3) |
| Hidden plugin command `request bgp rib query-routes` | reader | `internal/component/bgp/plugins/cmd/rib` `forwardRibRoutes` (this child); the `bmp` provider where it reaches `bgp-rib` (child 6) | `forwardRibRoutes` forwards by `cmdRibShow` today | Retargeted from `show bgp rib` to `request bgp rib query-routes` |
| Field `best-peer` and envelope `best-path` of `\| best` | writer | `internal/component/bgp/plugins/rib/rib_pipeline_best.go` `bestPathEnvelopeKey`, `bestResult` (child 5's directory) | Writes the key and the field | Replaced by child 5 with `routes` and the one BGP row, in the commit shared with this child |
| Field `best-peer` and envelope `best-path` of `\| best` | reader (this child) | `internal/component/bgp/plugins/cmd/rib/rib.go` `fieldBestPeer` and the `\| best` column order; `rib_shape_test.go`, `rib_stage3_test.go`; `internal/component/bgp/plugins/cmd/peer/peer_shape_test.go`, `summary_test.go`; `internal/plugins/help/help_command_plugin_test.go` | Same grep, for `best-peer` and `"best-path"` | Converted in the commit shared with child 5 (AC-13); the other readers are child 5's and children 12 and 13's |
| View `\| sent` of BGP's table | writer | `internal/component/bgp/plugins/cmd/rib/rib.go` `pipeOpSent` | Declared view | Deleted; parsing in `bgp-rib` deleted by child 5 |
| View `\| sent` of BGP's table | reader | `internal/plugins/help/help_ai.go` scopes and example; `.ci` tests and docs using `\| sent` | Example lines | Converted to `\| advertised` |
| `show bgp rib \| limit protocol bmp` | writer | `internal/component/bgp/plugins/cmd/rib/rib.go` (`protocol` key), `bgp-rib` `showProtocolPipeline` | BMP route view through BGP's table | Deleted with `show bgp rib`; `show rib bmp` is child 6's |
| `show bgp rib \| limit protocol bmp` | reader | `internal/component/lg/handler_api.go` `cmdRIBBMPPeer`, `internal/component/bgp/plugins/bmp/cmd_show_view.go` `branchRIB`, `help_ai.go` filter line | BMP route view | Converted by child 6 in the implementation commit shared with this child (Depends, A-2); the help line by this child |

### Integration Points
- Child 1's provider registry: `bgp-cmd-rib` registers `(show rib, bgp)`.
- Child 3's registered leftover-word redirect: declared by `cmd/rib` on the provider (`ribProviderRedirect`).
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
| A-1 | Children 4, 5, 6, 11, 12, 13 and 14 land in one implementation commit: this child points `forwardRibRoutes` at `bgp-rib`'s hidden plugin command `request bgp rib query-routes`, which child 5 introduces in place of the plugin command `show bgp rib`, and deleting `show bgp rib` breaks every sender the siblings convert | `forwardRibRoutes` forwards by the plugin command name `show bgp rib`; no alias may keep both names (I-5); main session split of 2026-12-15 and its review of the same day | A commit between them forwards to a command that no longer exists, or leaves senders of a deleted path | Shared implementation commit `e78b5dc8b7` landed all seven children together; `show-rib-bgp-provider.ci` and `show-rib-bgp-provider-forked.ci` PASS | confirmed |
| A-2 | Child 6, in the same commit, makes the `bmp` provider answer `show rib bmp` and converts every `show bgp rib \| limit protocol bmp` sender | Child 6's census | A sender of BMP's routes is left on a deleted path | `e78b5dc8b7` landed child 6 (`show-rib-6-bmp` closed in `72bb4976fc`); AC-10 `git grep -l -w 'show bgp rib'` finds zero live BMP senders | confirmed |
| A-3 | The census of 2026-12-15 found every user | `git grep` | A sender stays red | `git grep -l -w 'show bgp rib'` leaves only permitted survivors; `./le cli dispatch check`, `./le cli catalog check`, `./le cli grammar` PASS on `e78b5dc8b7` | confirmed |
| A-4 | No registered `redistevents` protocol name or `show rib` shared view collides with BGP's extra views | Child 1 collision checks | Registration refused at start | `TestBGPProviderRegistered` (`internal/component/bgp/plugins/cmd/rib/show_rib_provider_test.go`) PASS; `show-rib-bgp-provider.ci` starts daemon cleanly | confirmed |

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
| AC-3 | `show rib bgp` with each view `\| received`, `\| advertised`, `\| sent-received`, `\| candidates`, `\| best`, `\| reason`, `\| adj-rib-in`, `\| pre-policy`, `\| status`, `\| summary`, `\| count`, `\| totals`, `\| histogram`, `\| graph`, and with the shared views `\| hidden`, `\| ecmp` | Each BGP view answers over the same routes as its `show bgp rib` view did, and in the same format (with `\| count`, `\| status` and `\| summary` in the generic's format, child 5 C-12) but for the three child 5 converts to `show rib`'s: `\| best` (rows under `routes`), `\| totals` (the rows of `ribrows.Totals`, which count routes, prefixes and selected routes) and `\| histogram` (the rows of `ribrows.Histogram`, which count prefixes for each length, `null` where a family has none); child 5's tests prove the three; `\| adj-rib-in` and `\| pre-policy` reach `bgp-adj-rib-in` as today; `\| hidden` answers the BGP rows with `hidden` true, each with its `hidden-reason`, and `\| ecmp` the selected BGP rows whose `ecmp-paths` is not null (row values: child 5); neither is refused | None |
| AC-4 | `show rib bgp \| sent` | The ordinary unknown-view refusal, naming no replacement (C-2 of the original, Ruling 2) | None |
| AC-5 | `show bgp rib`, `show bgp rib 192.0.2.0/24`, `show bgp rib \| best`, `show bgp rib rpf family ipv4/unicast address 192.0.2.1`, `show bgp <TAB>` | The ordinary refusal of an unknown child word after `show bgp`, naming no replacement; completion and help offer no `rib` after `show bgp`; no YANG node, registration, selector or child boundary names `show bgp rib` | A literal inside `TestShowBGPRibDeleted` and `show-rib-bgp-deleted-spellings` proving the refusal (umbrella D-5) |
| AC-6 | `show rib bgp member-a`, `show rib bgp 65000`, `show rib bgp ipv4/unicast`, `show rib bgp 65000:100`, `show rib bgp 10.1.1.1`, `show rib bgp 10.0.0.0/24`, `show rib bgp 10.`, `show rib bgp 10`, `show rib bgp 256.` | Each is refused as a leftover word, the fix read from BGP's redirect registered for the provider: `show rib bgp \| limit peer member-a`, `\| limit asn 65000`, `\| limit family ipv4/unicast`, `\| limit community 65000:100`, `\| limit longest-match 10.1.1.1`, `\| limit exact 10.0.0.0/24`, `\| limit prefix 10.`, `\| limit prefix 10` (the `ip-prefix-fragment` kind accepts `10` as the start of an IPv4 prefix, tried before `asn`, as the 2026-12-12 row names it), and for `256.` no key, the fix showing the IP forms; no redirect is registered for `show bgp rib`. A word naming a view of BGP's provider runs no view: `show rib bgp received` is refused with the one fix `show rib bgp \| received`, and the view runs only through the pipe (the 2026-12-09 rows: a view is never taken from two or more words) | None |
| AC-7 | `show bgp`, `show bgp peer`, `show bgp \| summary`, `show bgp peer \| limit family ipv4/unicast` with routes received; the same with `bgp-rib` absent | The RIB's counts (`routes-accepted`, the RIB entries, the table version) equal those `show rib bgp \| status` answers; `fetchRIBSummary` dispatches `show rib \| limit protocol bgp [\| limit peer <addrs>] [\| limit family <f>] \| status`; with `bgp-rib` absent the count keys are omitted, never written as zero | None |
| AC-8 | `help ai`, `show skill <name>` for each bundled skill naming BGP routes, the `meta/cmd` help tests | Every line names `show rib bgp ...` or `show rib rpf ...` with every `\| limit` before every view, no `\| sent`, and BMP's routes as `show rib bmp` | None |
| AC-9 | `bgp-rib` and `bgp-adj-rib-in` run forked | `show rib bgp` with each view of AC-3 answers the same JSON as internal | None |
| AC-10 | Every user of `show bgp rib` and `show bgp rib rpf` in this child's directories, and every `.ci` test, demo, doc page (those under `ai/` and `features/` included) and live spec under `plan/` naming them as a command | Converted in this work; with children 11 to 14 in the same commit, `git grep -w 'show bgp rib'` finds no line outside the survivors. The prose, examples and `## Facts` rows of `docs/architecture/api/commands.md` and `docs/architecture/cli/command-completion.md` are converted; their `## Design decisions` rows are survivors | The `## Design decisions` rows that show `show bgp rib`, each unchanged until Thomas rewords it through `decision-change` (a decision row changes only with his words): on `docs/architecture/api/commands.md` the row of 2026-11-24 (uniform route payload), the two of 2026-12-10 (the type of each `\| limit` key; the `family` key of `show bgp` and `show bgp rib`), the one of 2026-12-11 (an object named like a child command), the two of 2026-12-12 (the one IP word; `\| limit` is pre-processing) and the one of 2026-12-14 (the BGP peers are their own subject), and on `docs/architecture/cli/command-completion.md` the row of 2026-12-10. The `revision` statements of `ze-rib-cmd.yang`, the module's own history. The news fragments of this spec set, which announce the deletion, and the set's own specs until each closes. The AC-5 refusal literals; the survivors of umbrella AC-2 (`plan/release/features/spec-show-rib-0-umbrella.md`: history records, recordings, published captures and archived specs kept byte for byte); the D-3 files of child 13 (`spec-show-rib-13-bgp-tooling-senders`) and the replay literals of its AC-9 |
| AC-11 | A received BGP route on `show rib bgp \| json` | Its row follows the provider row contract (Design presentation): fourteen core keys, `protocol` `bgp`, `selected` true on BGP's best path and on each of its multipath siblings and false on every other received path (child 5 C-7), `table` `default`, `distance` `null`, `hidden` true with its `hidden-reason` on a path the decision process does not admit (child 5 C-4) and false with `null` otherwise, `ecmp-paths` an integer of at least 2 on every row of an equal-cost group and `null` on a single-path row, one row per equal-cost next hop, BGP path attributes under `attributes` | None |
| AC-12 | `show rib bgp \| limit covering 10.1.1.1`, `show rib bgp \| limit longer 10.0.0.0/8` | `covering` returns the BGP rows of every prefix containing the address, `longer` those of every prefix inside `10.0.0.0/8` (original AC-16 for this provider) | None |
| AC-13 | The readers of `best-peer` and of the old `show bgp rib` declarations in this child's directories: `internal/component/bgp/plugins/cmd/rib` (`fieldBestPeer`, the `\| best` columns and address fields, `rib_shape_test.go`, `rib_stage3_test.go`), `internal/component/bgp/plugins/cmd/peer/peer_shape_test.go`, `summary_test.go`, `internal/plugins/help/help_command_plugin_test.go` | Converted in the commit shared with child 5 to the provider's declarations and child 5's row (`routes`, `selected`, `attributes.peer`, `ecmp-paths`); `git grep` for `best-peer` and `best-path` in these directories finds no key, field, envelope or column | Text that declares and reads neither: the BGP term "best-path" for RFC 4271's route selection in a description (`\| reason` in `show_rib_provider.go`, `request bgp rib withdraw peer` in `ze-rib-cmd.yang`), and the comments and the assertion that say the provider declares no `best-peer` field and no best-path order (`rib.go`, `provider_answer_test.go`) |
| AC-14 | `ze-rib-cmd.yang`, `bgp-cmd-rib`'s RPC registrations, `bgp-rib`'s `commandDecls`, a `show rib bgp` line in-process and forked | `request bgp rib provider-query` has exactly one YANG node (hidden, in `ze-rib-cmd.yang`) and one engine registration (`bgp-cmd-rib`, wire method `ze-bgp:rib-provider-query`, handler `forwardRibRoutes`), and no plugin declares it; `request bgp rib query-routes` has exactly one hidden command node (in `ze-rib-cmd.yang`, wire method `ze-bgp:rib-query-routes`), one plugin declaration (`bgp-rib`, child 5) and one engine proxy of the same name (`bgp-cmd-rib`, a proxy registration that forwards to the plugin command), as each hidden `bgp-adj-rib-in` query has (C-3); `forwardRibRoutes` forwards to the plugin command `request bgp rib query-routes` through `ForwardToPlugin`, which finds the plugin's command and never an engine handler, and never to `request bgp rib provider-query`, so a `show rib bgp` line reaches `forwardRibRoutes` once and `bgp-rib`'s command once; no node or registration of `show bgp rib` or `show bgp rib rpf` remains (D-1) | None |
| AC-15 | `show rib bgp \| table`, `show rib bgp \| status \| resolve`, `show rib bgp \| select <TAB>`; the declarations `registerProviderAnswer` puts on `request bgp rib provider-query` | `\| table` renders BGP's rows in BGP's column order (the core keys of a `show rib` row first) with BGP's table cells (each attribute's `value` child shown for `as-path`, `origin`, `local-preference`, `med`, `community`, `large-community`, `extended-community`); `\| resolve` decorates BGP's address fields `address`, `peer` and `next-hop`, the ones child 5's row keeps, on the route rows and on the `\| status` rows; no `best-peer` field and no best-path column order is declared, because `\| best` answers the one BGP row (AC-13); Tab offers BGP's column names. Each reads the provider's hidden command's declarations through `pipePartition.renderCommand()`, never `show rib`'s, with no fallback (Key Design Decisions, 2026-12-17) | None |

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
| `TestBGPProviderRegistered` | AC-1, AC-2, AC-3, AC-14: one `(show rib, bgp)` provider, its keys with kinds, views, families, hidden RPC `request bgp rib provider-query` registered once engine-side and hidden at its path; the three C-1 kinds registered once | PASS (`e78b5dc8b7`) |
| `TestProviderQueryForwardsToQueryRoutes` | AC-14: `forwardRibRoutes` forwards a non-Adj-RIB-In line to `request bgp rib query-routes`, the Adj-RIB-In views to the hidden `bgp-adj-rib-in` commands, and never to `request bgp rib provider-query` | PASS (`e78b5dc8b7`) |
| `TestBGPProviderLeftoverRedirect` | AC-6 | PASS (`e78b5dc8b7`) |
| `TestShowBGPRibDeleted` | AC-4, AC-5 | PASS (`e78b5dc8b7`) |
| `TestFetchRIBSummaryShowRib` | AC-7 | PASS (`e78b5dc8b7`) |
| `TestHelpAINamesShowRib` | AC-8 | PASS (`e78b5dc8b7`) |
| `TestProviderLineRendersByHiddenCommand` | AC-15, the shared path over a test provider: a line that selects a provider (one-word and pipe form) takes the hidden command's column order on the dispatch line, the stream line and the counted document, while bare `show rib` keeps its own; `\| resolve` is admitted there and decorates the hidden command's address fields (`backup` under `attributes` included), and is refused on bare `show rib`, which declares none (`internal/component/command`) | PASS (`e78b5dc8b7`) |
| `TestProviderLineCompletesByHiddenCommand` | AC-15, the shared path over a test provider: Tab after `\| select` offers the hidden command's columns in its order, and after `\| ` offers `resolve` only where the hidden command declares address fields (`internal/component/command`) | PASS (`e78b5dc8b7`) |
| `TestBGPProviderAnswerDeclarationsReadOnTheLine` | AC-15 for BGP: `request bgp rib provider-query` declares the address fields `address`, `peer`, `next-hop` and two column orders, `ribrows.CoreColumns()` first and the `\| status` record second, neither naming `best-peer`; on `show rib \| limit protocol bgp \| resolve \| json` the three are decorated on a route row; `\| text` shows the `as-path` cell's `value` child, hides its flags, and puts `prefix` before `family` (`internal/component/bgp/plugins/cmd/rib`). It asserts no `\| status` row and one of the seven cells | PASS (`e78b5dc8b7`) |
| `TestOSPFRibFastRerouteResolveNamesBackup` | AC-15, for the same render path on another provider: `show rib ospf \| fast-reroute \| resolve` adds the name of the OSPF `backup` address, which only `show ospf rib` declares (`internal/plugins/ospf`; also listed in `spec-show-rib-7-ospf`) | PASS (`e78b5dc8b7`, closed in `7d00034d54`) |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `\| limit asn` (kind `as-number`, unchanged) | 0-4294967295 | 4294967295 | -1 | 4294967296 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-bgp-provider` | `test/plugin/` | AC-1, AC-2, AC-3, AC-11, AC-12, story 1 | PASS (`e78b5dc8b7`) |
| `show-rib-bgp-provider-forked` | `test/plugin/` | AC-9 | PASS (`e78b5dc8b7`) |
| `show-rib-bgp-deleted-spellings` | `test/ui/` | AC-4, AC-5, AC-6, story 3 | PASS (`e78b5dc8b7`) |
| Converted tests naming `show bgp rib` | existing locations | AC-7, AC-10, story 2 | PASS (`e78b5dc8b7`) |

### Interop Tests (Scope: protocol)
N-A: no wire-visible protocol behavior changes. The interop checkers that send `show bgp rib` are converted by child 13.

## Subsystems changed
- `internal/component/command` - provider-line rendering, residual `| resolve`/`| origin` address-field binding, residual admission and Tab completion reading the selected provider's hidden command declarations with no fallback to the command's own declarations; tests
- `internal/component/bgp/plugins/cmd/rib` - the `bgp` provider and its engine-side hidden RPC `request bgp rib provider-query`, whose `forwardRibRoutes` forwards to `bgp-rib`'s `request bgp rib query-routes`; the hidden YANG nodes of both names; deletion of `show bgp rib`, `show bgp rib rpf`, `| sent`, their YANG, selector and child boundary; tests and comments
- `internal/component/bgp/plugins/cmd/peer` - `ribStatusLine` and `fetchRIBSummary` on the canonical `show rib` line; tests and comments
- `internal/component/bgp/plugin` - only the value kinds the provider's keys and redirect name: the kinds of `origin`, `rpki`, `stale` (C-1) and `mistyped-ip-form`; the redirect itself is declared by `cmd/rib` on the provider (`ribProviderRedirect`), and the `show bgp rib` registration is removed; tests and comments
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
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`: RIB commands (its prose; no decision row, whose rewording is put to Thomas) |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/cli.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | Yes | `website/data/command-equivalents.json` |
| 12 | Internal architecture changed? | Yes | `internal/component/bgp/plugins/cmd/README.md` (`rib` package line), `docs/architecture/cli/output-and-pipes.md` ("One command for many protocols: protocol providers": provider-line rendering, residual binding/admission and completion read the provider's hidden command declarations), and the prose of `docs/architecture/cli/command-completion.md` that shows `show bgp rib`. Its 2026-12-10 decision row is no edit of this work (AC-10) |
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
| D-1 | Two hidden commands with distinct names, each part of each with one owner, so no name is registered twice and no forward reaches its own caller. (a) `request bgp rib provider-query` is the `bgp` provider's hidden RPC: an engine-side `RPCRegistration` of `bgp-cmd-rib` (this child) whose handler is today's `forwardRibRoutes`, replacing the registration of `show bgp rib`; its node (hidden by `ze:hidden`, no leaf, the pipe stages as its input) is written by this child in `ze-rib-cmd.yang`; no plugin declares it. Child 2's provider dispatch resolves it through the dispatcher's normal lookup, engine-side `RegisterRPCs` handlers first, then plugin commands, so the line reaches `forwardRibRoutes` in the engine. (b) The handler sends `\| adj-rib-in`, `\| pre-policy` and their `\| status` to the hidden `bgp-adj-rib-in` commands as today, and every other line by `ForwardToPlugin` to `bgp-rib`'s plugin command `request bgp rib query-routes`. (c) `request bgp rib query-routes` is declared in `bgp-rib`'s `commandDecls` and answered by `showPipeline` (child 5) alone, and `bgp-cmd-rib` declares no plugin command. Its hidden command node (`ze:command "ze-bgp:rib-query-routes"`, pointing at the `ze-rib-api` rpc that the deleted `show bgp rib` node pointed at) sits in `ze-rib-cmd.yang` beside the nodes of the hidden `bgp-adj-rib-in` commands, written by this child (child 5 C-1); its `rpc` in `ze-rib-api.yang` is child 5's. That node is served by an engine proxy of the same name in `bgp-cmd-rib`, forwarding to the plugin command, as each hidden `bgp-adj-rib-in` query node is (C-3). The `bmp` provider (child 6) names a hidden RPC of its own, and where it reaches `bgp-rib` it calls `request bgp rib query-routes` | The dispatcher finds the engine handler by the first name and `ForwardToPlugin` finds the plugin command by the second, so neither lookup can land back on `forwardRibRoutes`, which one shared name would allow once the engine handler is looked up first. It is the proxy pattern `bgp-cmd-rib` already uses for the hidden `bgp-adj-rib-in` commands, an engine handler forwarding to a plugin command of another name; the routing between two plugins stays in one place |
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

None open. Decided by the main session on 2026-12-15 (C-1, C-2) and 2026-12-17 (C-3):

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | The original AC-3 adds BGP keys `origin`, `rpki`, `stale` that `show bgp rib` lacks today, without naming their value kinds | (a) enumerated kinds registered by BGP. (b) drop the three keys and keep `\| where` | (a): `origin` takes `igp`, `egp`, `incomplete` (RFC 4271 ORIGIN); `rpki` takes `valid`, `invalid`, `not-found` (RFC 6811 validation states); `stale` takes `gr`, `llgr`. This child declares the three keys on the `bgp` provider and registers their kinds in `internal/component/bgp/plugin`; child 5 implements the narrowing each one applies in `bgp-rib`'s pipeline, with its own acceptance criteria and tests |
| C-2 | Comments and test literals in packages that never dispatch `show bgp rib` | (a) scripted rename to a living path. (b) add them to umbrella AC-2's survivors | (a), carried by child 14: a comment naming a deleted command is stale |
| C-3 | AC-14 as first written asked for `request bgp rib query-routes` to have both one hidden command node and no engine registration. Ze's contracts make that impossible: a `ze:command` node needs a builtin handler (`TestEveryYANGCommandHasAHandler`, `./le doc yang-contract command-contract`), and a compiled-in plugin's command must stand on a `ze:command` node (`refuseNodelessCommands`) | (a) an engine proxy of the same name, `ze-bgp:rib-query-routes`, forwarding to the plugin command. (b) a hidden navigation container with no `ze:command` | (a), decided by the main session on 2026-12-17: it is the mechanism Ze already uses for every hidden plugin-answered command (the hidden `bgp-adj-rib-in` query commands, IS-IS's `show isis rib`); (b) would invent a second pattern. `forwardRibRoutes` still reaches the plugin command directly through `ForwardToPlugin`, so D-1's one-owner-per-name routing holds |

### Documents departed from

| Page, row | Departure |
|-----------|-----------|
| The `## Design decisions` rows naming `show bgp rib`: seven on `docs/architecture/api/commands.md` and the 2026-12-10 row of `docs/architecture/cli/command-completion.md` (AC-10 names each; umbrella "Documents departed from", the rows for child 4) | No departure: the rules hold. Once `show bgp rib` is deleted, their `show bgp rib` examples become outdated; a decision row changes only with Thomas's words, so their rewording is put to him through `decision-change` and is not made in this work |

## Implementation Steps

1. **Phase: provider** -- register `request bgp rib provider-query` (handler `forwardRibRoutes`, forwarding to `request bgp rib query-routes`) and `(show rib, bgp)` with keys, kinds (C-1), views, families and that hidden RPC; move the redirect.
   - Tests: `TestBGPProviderRegistered`, `TestProviderQueryForwardsToQueryRoutes`, `TestBGPProviderLeftoverRedirect`
2. **Phase: delete** -- delete `show bgp rib`, `show bgp rib rpf`, `| sent`, their YANG, selector and child boundary; convert `ribStatusLine`. In one commit with children 5, 6, 11, 12, 13, 14 (A-1).
   - Tests: `TestShowBGPRibDeleted`, `TestFetchRIBSummaryShowRib`, `show-rib-bgp-provider`, `show-rib-bgp-deleted-spellings`, `show-rib-bgp-provider-forked`
3. **Phase: convert users** -- `help_ai.go`, the skill bundles, the meta tests; scripted rename over the `.ci` tests, docs, the pages under `ai/` and `features/`, the live specs under `plan/`, demos and the website posts under `website/changes` and `website/blog` that name `show bgp rib` (27 files on 2026-12-15; website pages are not history records, `ai/META-DECISIONS.md`), with the same map and every `\| limit` before every view; edit the pages of the Documentation Update Checklist.
   - Tests: `TestHelpAINamesShowRib`; verify with the AC-10 grep, `./le cli dispatch check`, `./le cli catalog check`, `./le cli grammar`

### Progress (2026-12-17, nothing run yet)

| Step | State |
|------|-------|
| Phase 1, provider | Written: the `bgp` provider (`show_rib_provider.go`), `ze-bgp:rib-provider-query` registered with handler `forwardRibRoutes` forwarding to `request bgp rib query-routes`, the C-1 kinds, BGP's redirect moved to the provider; tests `TestBGPProviderRegistered`, `TestProviderQueryForwardsToQueryRoutes`, `TestBGPProviderLeftoverRedirect`, `TestRIBFilterKindsAcceptOnlyTheirWords` written |
| Phase 2, delete | Written: the `show bgp rib` and `show bgp rib rpf` registrations, selector, child boundary and `\| sent` deleted from `cmd/rib`; `ze-rib-cmd.yang` revision 2026-12-17 deletes both nodes and adds the hidden `provider-query` and `query-routes` nodes, the latter pointing at the `ze-rib-api` rpc the deleted node pointed at (child 5 renames that rpc and its pointer together); the engine proxy of `query-routes` (C-3); `ribStatusLine` on `show rib \| limit protocol bgp` |
| Phase 2, tests | Owed: the judge-gated conversions of the old `show bgp rib` tests in `cmd/rib`, `bgp/plugin`, `cmd/peer` (another agent, 2026-12-17), and of the tests outside this child's directories that name `ze-bgp:rib-routes` or `ze-bgp:rib-rpf` (`internal/component/config/yang`, `internal/component/config/schema/cli`, `test/parse/cli-schema-methods.ci`, `test/ui/help-ai-json-methods-answer.ci`, the `wire-methods` snapshot of `internal/component/plugin/all`); `TestShowBGPRibDeleted`, `TestFetchRIBSummaryShowRib` and the three `.ci` tests not written |
| Phase 3, users | Written: `help ai` (`help_ai.go`), the `ze-diagnostics` and `ze-full` skill bundles, the `cmd/peer` child-boundary comment. Owed: `TestHelpAINamesShowRib`, the meta tests, the scripted rename of the `.ci` tests, docs, demos and website posts, the Documentation Update Checklist pages |
| Provider answer declarations (2026-12-17) | Written, uncommitted, not run: a line that selects a provider renders, binds `\| resolve`/`\| origin`, admits the residual chain and completes by the provider's hidden command (`pipePartition.renderCommand()`, `renderStyle()`, the residual re-bind in `partitionPipeChainWith`, every rendering, admission and completion site); BGP's `registerProviderAnswer()` declares `ShapeTab`, `ribrows.CoreColumns()` plus the status order, the address fields `address`, `peer`, `next-hop` (no `best-peer`, no best-path order: judge finding of 2026-12-17, AC-13) and seven `ChildFieldCell` cells on `request bgp rib provider-query`; `docs/architecture/cli/output-and-pipes.md` states the rule. Tests `TestProviderLineRendersByHiddenCommand`, `TestProviderLineCompletesByHiddenCommand`, `TestBGPProviderAnswerDeclarationsReadOnTheLine`, `TestOSPFRibFastRerouteResolveNamesBackup` written (AC-15) |
| Round 3 test changes in `cmd/rib` (2026-12-17) | Written, uncommitted, not run, each unit under its row in the main thread's weakening approvals (R3-1..R3-4 of the third judge): `decodeFixture` and `sortedRecordKeys` moved unchanged from HEAD into `provider_answer_test.go` (with the `slices` import), `samePipeOperation` and `declaredNames` into `show_rib_provider_test.go`; `rib_shape_test.go` (R3-1) and `pipe_operations_test.go` (R3-3, `TestRibDeclaresTheWordsItsReadersAccept` deleted, the file then empty) emptied to their header and package clause; `TestShowBGPRIBUnifiedLimitAndBestWiring`, `loadStage3RibYANG` and their imports deleted from `rib_stage3_test.go` (R3-2), `TestShowBGPRIBAdjRIBInForwardingWiring` kept; `TestShowBGPRIBTailIsJudgedByTheDispatcher` and `recordRibPaths` deleted from `tail_judgment_test.go` (R3-4). `gopls check` over every file of `cmd/rib` is clean. The commit passes `internal/component/bgp/plugins/cmd/rib/rib_shape_test.go` and `internal/component/bgp/plugins/cmd/rib/pipe_operations_test.go` to `./le commit create ... remove`. Condition, from the judge's R3-1 approval: `rib_shape_test.go` is removed only in the commit that adds `internal/component/bgp/plugins/rib/show_rib_row_test.go` (`TestBGPBestEnvelope`, `TestBGPRowCoreKeysAndAttributes`) |
| Decision rows | The `docs/architecture/api/commands.md` rows that name `show bgp rib` (Uniform route payload shape, per-command `\| limit` key types, `show bgp` and `show bgp rib` family type, configured object named like a child word, one word after `show bgp rib`, `\| limit` is pre-processing, the BGP peers as their own subject) and the 2026-12-10 row of `docs/architecture/cli/command-completion.md` owe their rewording to `show rib bgp`; a decision row changes only with Thomas's words, so the main session puts the wording to him |

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-15 each at file:line |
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
| A `show rib` line whose partition selects a protocol provider renders by the provider's hidden command's declarations, with no fallback to `show rib`'s: the table style (columns, cells), the address fields bound to `\| resolve` and `\| origin`, the admission of `\| resolve`, and Tab's column names (main session, 2026-12-17) | A new `ProtocolProvider` field carrying the provider's columns and address fields; falling back to `show rib`'s declarations where the hidden command declares none; keeping every renderer on `show rib`'s declarations | The provider's `CommandDecl` (and its engine-side registrations) already carries Columns and AddressFields, because the answer is `show rib`'s envelope; a provider field would declare the same fact a second time. Reading only `show rib`'s declarations left OSPF's `backup` address dead (`show rib ospf \| fast-reroute \| resolve` never added `backup-name`) and gave BGP nowhere read to declare its column orders, table cells and address fields |

## Known Limitations
- BGP routes appear on bare `show rib` only as the paths BGP offered the Loc-RIB: for one unicast prefix up to three, told apart by `attributes.instance` (the unicast winner, an aggregate BGP originates, the labeled-unicast winner; child 3 AC-1). `show rib bgp` is BGP's full table.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-15 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/command/`, `./le test unit pkg path ./internal/component/bgp/plugins/cmd/rib/`, `./le test unit pkg path ./internal/component/bgp/plugins/cmd/peer/`, `./le test unit pkg path ./internal/component/bgp/plugin/`, `./le test unit pkg path ./internal/plugins/help/`, `./le test unit pkg path ./internal/plugins/skills/`, `./le test unit pkg path ./internal/plugins/meta/cmd/`, `./le test functional plugin`, `./le test functional ui`, `./le cli dispatch check`, `./le cli catalog check`, `./le cli grammar`
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit:** the main session commits the set; this child's implementation commit is shared with children 5, 6, 11, 12, 13, 14

---

## Implementation Summary

### What Was Implemented
- Landed in shared implementation commit `e78b5dc8b7` (`bgp, bmp, rib: move BGP, BMP, and Adj-RIB-In onto show rib`):
  - Registered the `bgp` protocol provider on `show rib` (`ribProvider`, `ribProviderKeys`, `ribProviderViews`, `ribProviderRedirect` in `internal/component/bgp/plugins/cmd/rib/show_rib_provider.go`, registered from `init` in `internal/component/bgp/plugins/cmd/rib/rib.go`) with hidden engine-side RPC `request bgp rib provider-query` (`ze-bgp:rib-provider-query`, handler `forwardRibRoutes`), extra `| limit` keys (`peer`, `asn`, `path`, `regexp`, `community`, `community-list`, `as-path-list`, `origin`, `rpki`, `stale`), BGP views (`received`, `advertised`, `sent-received`, `candidates`, `reason`, `adj-rib-in`, `pre-policy`, `status`, `summary`, `count`, `first`, `last`, `match`, `depth`, `recursive`, `cidr-only`, `graph`), and IP-first leftover-word redirect (`longest-match`, `exact`, `prefix`, `asn`, `family`, `community`, `mistyped-ip-form`, `peer`).
  - Registered the three enumerated C-1 value kinds (`bgp-origin`, `rpki-validation-state`, `bgp-stale`) via `init`, `checkBGPOrigin`, `checkRPKIValidationState`, `checkBGPStale` in `internal/component/bgp/plugin/register_rib_filter_kinds.go`, and retained only the value kinds (`rib-path-pattern`, `as-path-regexp`, `community`, `mistyped-ip-form`) in `internal/component/bgp/plugin/register_rib_value_kinds.go`, removing the retired `show bgp rib` leftover-word redirect.
  - Deleted `show bgp rib`, `show bgp rib rpf`, and `| sent` from `internal/component/bgp/plugins/cmd/rib/rib.go`, `internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang`, and `internal/component/plugin/all/testdata/wire-methods.snapshot`; added hidden YANG nodes `request bgp rib provider-query` (`ze-bgp:rib-provider-query`) and `request bgp rib query-routes` (`ze-bgp:rib-query-routes`, with engine proxy in `positionalCommands` per C-3); retargeted `forwardRibRoutes` to `bgp-rib`'s hidden `request bgp rib query-routes` and `bgp-adj-rib-in`'s hidden queries.
  - Declared BGP's provider answer metadata (`ShapeTab`, `ribrows.CoreColumns()` and `| status` column orders, `address`/`peer`/`next-hop` address fields, and seven `ChildFieldCell` attribute value cells, with no `best-peer` or best-path column order) on `request bgp rib provider-query` (`registerProviderAnswer` in `internal/component/bgp/plugins/cmd/rib/rib.go`), consumed via `pipePartition.renderCommand`, `pipePartition.renderStyle`, and `partitionPipeChainWith` (`internal/component/command/pipe_partition.go`).
  - Converted `ribStatusLine` and `fetchRIBSummary` (`internal/component/bgp/plugins/cmd/peer/summary.go`) to dispatch `show rib | limit protocol bgp [| limit peer <addrs>] [| limit family <f>] | status`, preserving nil-pointer omission when `bgp-rib` is absent.
  - Updated `help ai` (`printRIBPipeline`, `printRecipes`, `printCommonErrors` in `internal/plugins/help/help_ai.go`), bundled skills (`internal/plugins/skills/data/ze-diagnostics.md`, `ze-full.md`), meta tests, `.ci` functional tests, docs, website data/posts, and added unit and functional test suites (`TestBGPProviderRegistered`, `TestProviderQueryForwardsToQueryRoutes`, `TestBGPProviderLeftoverRedirect`, `TestShowBGPRibDeleted`, `TestFetchRIBSummaryShowRib`, `TestHelpAINamesShowRib`, `TestBGPProviderAnswerDeclarationsReadOnTheLine`, `TestRIBFilterKindsAcceptOnlyTheirWords`, `test/plugin/show-rib-bgp-provider.ci`, `test/plugin/show-rib-bgp-provider-forked.ci`, `test/ui/show-rib-bgp-deleted-spellings.ci`).

### Bugs Found/Fixed
- None newly introduced during closure; all implementation review findings (including moving answer declarations onto `request bgp rib provider-query` and removing retired `best-peer` / `best-path` declarations per AC-13/AC-15) were fixed and verified before `e78b5dc8b7` landed.

### Documentation Updates
- `features/bgp-protocol.md` (updated in `e78b5dc8b7` with BGP provider verification row citing `cmd/rib/show_rib_provider.go`).
- `internal/component/bgp/plugins/cmd/README.md` (`rib` package entry updated in `e78b5dc8b7` to describe `bgp` provider registration, `request bgp rib provider-query`, and `request bgp rib query-routes`).
- `docs/architecture/cli/output-and-pipes.md` ("One command for many protocols: protocol providers" updated with `pipePartition.renderCommand` / `renderStyle` rule and source anchor `internal/component/command/pipe_partition.go -- partitionPipeChain, pipePartition.renderCommand, pipePartition.renderStyle`).
- `docs/architecture/api/commands.md`, `docs/architecture/cli/command-completion.md`, `docs/guide/command-reference.md`, `docs/guide/cli.md`, `docs/features/plugins.md`, `website/data/command-equivalents.json`, and all other `docs/` and `website/` pages naming `show bgp rib` or `show bgp rib rpf` converted in `e78b5dc8b7` (leaving only the eight AC-10 `## Design decisions` rows awaiting Thomas's rewording via `decision-change`).
- `website/changes/fragments/show-rib-4-bgp-commands.md` added for operator-facing release/weekly notes.
- `./bin/le-show-rib/le doc check all`: all in-repo checks PASS (YANG/handler contract 574 commands, command usage contract 0 violations, help shape 834 nodes, 0 broken source anchors in Spec 4 files, rules render/round-trip/gate-map/format/digest, discovery indexes, doc hierarchy, doc coverage, 3189/3189 digest anchors); only sibling-checkout `../wiki/command-catalog.md` and `../gh-pages/data/cli-commands.json` reads were blocked by the subagent sandbox.

### Deviations from Plan
- Choice C-3 (decided by main session 2026-12-17): `request bgp rib query-routes` carries an engine proxy registration in `positionalCommands` (`internal/component/bgp/plugins/cmd/rib/rib.go`) so `ze:command` satisfies `TestEveryYANGCommandHasAHandler` and `refuseNodelessCommands`, matching the existing hidden `bgp-adj-rib-in` query proxies; `forwardRibRoutes` still forwards directly via `ForwardToPlugin` to `bgp-rib`'s plugin command.
- `request bgp rib query-routes` in `ze-rib-cmd.yang` carries an optional keyword-only `protocol` leaf (used by internal callers such as `bgp-bmp` for child 6's non-BGP protocol namespace).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Register `bgp` protocol provider on `show rib` with keys, kinds, views, families, redirect, and hidden RPC `request bgp rib provider-query` | Done | `internal/component/bgp/plugins/cmd/rib/show_rib_provider.go` (`ribProvider`, `ribProviderKeys`, `ribProviderViews`, `ribProviderRedirect`), `internal/component/bgp/plugins/cmd/rib/rib.go` (`init`) | Registers `(show rib, bgp)` and `ze-bgp:rib-provider-query` |
| Route `request bgp rib provider-query` to `bgp-rib`'s `request bgp rib query-routes` or `bgp-adj-rib-in` hidden commands | Done | `internal/component/bgp/plugins/cmd/rib/rib.go` (`forwardRibRoutes`, `forwardToAdjRIBIn`) | Routes `\| pre-policy` and `\| adj-rib-in` (plus status/summary) to `bgp-adj-rib-in`, all else to `request bgp rib query-routes` |
| Delete `show bgp rib`, `show bgp rib rpf`, and `\| sent` with YANG, selector, child boundary, and ordinary refusal | Done | `internal/component/bgp/plugins/cmd/rib/rib.go`, `internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang`, `internal/component/plugin/all/testdata/wire-methods.snapshot` | Verified by `TestShowBGPRibDeleted` and `test/ui/show-rib-bgp-deleted-spellings.ci` |
| Move BGP leftover-word redirect onto `bgp` provider (IP-first) and register C-1 kinds (`origin`, `rpki`, `stale`) | Done | `internal/component/bgp/plugins/cmd/rib/show_rib_provider.go` (`ribProviderRedirect`), `internal/component/bgp/plugin/register_rib_filter_kinds.go` (`init`, `checkBGPOrigin`, `checkRPKIValidationState`, `checkBGPStale`), `internal/component/bgp/plugin/register_rib_value_kinds.go` (`init`, `checkMistypedIPForm`) | `show bgp rib` redirect deleted |
| Convert `fetchRIBSummary` / `ribStatusLine` to canonical `show rib \| limit protocol bgp ... \| status` | Done | `internal/component/bgp/plugins/cmd/peer/summary.go` (`ribStatusCommand`, `ribStatusLine`, `fetchRIBSummary`) | Preserves nil-pointer omission when `bgp-rib` absent |
| Convert `help ai`, skill bundles, meta tests, `.ci` tests, docs, demos, and website pages | Done | `internal/plugins/help/help_ai.go` (`printRIBPipeline`, `printRecipes`, `printCommonErrors`), `internal/plugins/skills/data/ze-diagnostics.md`, `ze-full.md`, `docs/`, `website/` | Verified by `TestHelpAINamesShowRib`, `skills_show_rib_test.go`, AC-10 grep |
| Provider-line rendering, `\| resolve`/`\| origin` binding, admission, and Tab completion read provider hidden command declarations | Done | `internal/component/command/pipe_partition.go` (`pipePartition.renderCommand`, `pipePartition.renderStyle`, `partitionPipeChainWith`), `internal/component/bgp/plugins/cmd/rib/rib.go` (`registerProviderAnswer`) | No fallback to `show rib` declarations |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/component/bgp/plugins/cmd/rib/show_rib_provider.go` (`ribProvider`), `rib.go` (`init`); `TestBGPProviderRegistered`, `test/plugin/show-rib-bgp-provider.ci` | Shorthand and canonical form return identical JSON |
| AC-2 | Done | `show_rib_provider.go` (`ribProviderKeys`), `internal/component/bgp/plugin/register_rib_filter_kinds.go` (`checkBGPOrigin`, `checkRPKIValidationState`, `checkBGPStale`); `TestBGPProviderRegistered`, `TestRIBFilterKindsAcceptOnlyTheirWords`, `show-rib-bgp-provider.ci` | All 10 BGP keys + shared keys declared with kinds; invalid values refused before dispatch |
| AC-3 | Done | `show_rib_provider.go` (`ribProviderViews`), `rib.go` (`forwardRibRoutes`); `TestBGPProviderRegistered`, `TestProviderQueryForwardsToQueryRoutes`, `show-rib-bgp-provider.ci` | All BGP views, Adj-RIB-In views, `\| hidden`, `\| ecmp`, `\| totals`, `\| histogram` verified |
| AC-4 | Done | `show_rib_provider.go` (`ribProviderViews` omits `sent`); `TestShowBGPRibDeleted`, `test/ui/show-rib-bgp-deleted-spellings.ci` | `\| sent` gets ordinary unknown-view refusal naming no replacement |
| AC-5 | Done | `rib.go`, `ze-rib-cmd.yang`; `TestShowBGPRibDeleted`, `test/ui/show-rib-bgp-deleted-spellings.ci` | `show bgp rib`, `show bgp rib rpf` refused as unknown word after `show bgp`; omitted from completion |
| AC-6 | Done | `show_rib_provider.go` (`ribProviderRedirect`), `register_rib_value_kinds.go` (`checkMistypedIPForm`, `mistypedIPForm`); `TestBGPProviderLeftoverRedirect`, `test/ui/show-rib-bgp-deleted-spellings.ci` | IP forms tried first (`10` -> `\| limit prefix 10`, `256.` -> IP forms, `received` -> `\| received`) |
| AC-7 | Done | `internal/component/bgp/plugins/cmd/peer/summary.go` (`ribStatusCommand`, `ribStatusLine`, `fetchRIBSummary`); `TestFetchRIBSummaryShowRib`, converted `show bgp` summary `.ci` tests | Canonical line dispatched; counts omitted when `bgp-rib` absent |
| AC-8 | Done | `internal/plugins/help/help_ai.go` (`printRIBPipeline`, `printRecipes`, `printCommonErrors`), `internal/plugins/skills/data/ze-diagnostics.md`, `ze-full.md`; `TestHelpAINamesShowRib`, `skills_show_rib_test.go`, `help_rest_of_line_test.go` | `show rib bgp`, `show rib bmp`, `show rib rpf`, `\| limit` before views, no `\| sent` |
| AC-9 | Done | `rib.go` (`forwardRibRoutes`, `forwardToAdjRIBIn`); `test/plugin/show-rib-bgp-provider-forked.ci` | Forked `bgp-rib` and `bgp-adj-rib-in` verified external and answer identically |
| AC-10 | Done | `e78b5dc8b7`; `git grep -l -w 'show bgp rib'` | Only permitted survivors remain (8 decision rows, YANG revisions, negative-assertion tests, history records, open sibling specs, news fragments) |
| AC-11 | Done | `test/plugin/show-rib-bgp-provider.ci`, `show-rib-bgp-provider-forked.ci` | All 14 core keys, `protocol: "bgp"`, `table: "default"`, `distance: null`, `attributes` nested, envelope counters verified |
| AC-12 | Done | `test/plugin/show-rib-bgp-provider.ci` | `\| limit covering` and `\| limit longer` narrow BGP rows |
| AC-13 | Done | `rib.go` (`registerProviderAnswer`), `provider_answer_test.go`, `show_rib_provider_test.go`; `git grep 'best-peer\|best-path'` in Spec 4 dirs | Zero retired `best-peer` or `best-path` keys/fields/columns remain |
| AC-14 | Done | `rib.go` (`cmdRibProviderQuery`, `cmdRibQueryRoutes`, `init`, `positionalCommands`, `forwardRibRoutes`), `ze-rib-cmd.yang` (`provider-query`, `query-routes`); `TestBGPProviderRegistered`, `TestProviderQueryForwardsToQueryRoutes`, `show-rib-bgp-deleted-spellings.ci` | Distinct names and owners; `forwardRibRoutes` forwards via `ForwardToPlugin` to `request bgp rib query-routes` |
| AC-15 | Done | `internal/component/command/pipe_partition.go` (`pipePartition.renderCommand`, `pipePartition.renderStyle`, `partitionPipeChainWith`), `rib.go` (`registerProviderAnswer`); `TestProviderLineRendersByHiddenCommand`, `TestProviderLineCompletesByHiddenCommand`, `TestBGPProviderAnswerDeclarationsReadOnTheLine`, `TestOSPFRibFastRerouteResolveNamesBackup`, `show-rib-bgp-provider.ci` | Provider line renders, binds `\| resolve`, and completes from `request bgp rib provider-query` declarations |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestBGPProviderRegistered` | Done | `internal/component/bgp/plugins/cmd/rib/show_rib_provider_test.go` (`TestBGPProviderRegistered`) | PASS in `e78b5dc8b7` |
| `TestProviderQueryForwardsToQueryRoutes` | Done | `internal/component/bgp/plugins/cmd/rib/show_rib_provider_test.go` (`TestProviderQueryForwardsToQueryRoutes`) | PASS in `e78b5dc8b7` |
| `TestBGPProviderLeftoverRedirect` | Done | `internal/component/bgp/plugin/register_rib_provider_redirect_test.go` (`TestBGPProviderLeftoverRedirect`) | PASS in `e78b5dc8b7` |
| `TestShowBGPRibDeleted` | Done | `internal/component/bgp/plugins/cmd/rib/show_bgp_rib_deleted_test.go` (`TestShowBGPRibDeleted`) | PASS in `e78b5dc8b7` |
| `TestFetchRIBSummaryShowRib` | Done | `internal/component/bgp/plugins/cmd/peer/rib_summary_show_rib_test.go` (`TestFetchRIBSummaryShowRib`) | PASS in `e78b5dc8b7` |
| `TestHelpAINamesShowRib` | Done | `internal/plugins/help/help_ai_show_rib_test.go` (`TestHelpAINamesShowRib`) | PASS in `e78b5dc8b7` |
| `TestProviderLineRendersByHiddenCommand` | Done | `internal/component/command/provider_render_test.go` (`TestProviderLineRendersByHiddenCommand`) | PASS in `e78b5dc8b7` |
| `TestProviderLineCompletesByHiddenCommand` | Done | `internal/component/command/provider_render_test.go` (`TestProviderLineCompletesByHiddenCommand`) | PASS in `e78b5dc8b7` |
| `TestBGPProviderAnswerDeclarationsReadOnTheLine` | Done | `internal/component/bgp/plugins/cmd/rib/provider_answer_test.go` (`TestBGPProviderAnswerDeclarationsReadOnTheLine`) | PASS in `e78b5dc8b7` |
| `TestOSPFRibFastRerouteResolveNamesBackup` | Done | `internal/plugins/ospf/show_rib_provider_resolve_test.go` (`TestOSPFRibFastRerouteResolveNamesBackup`) | PASS in `e78b5dc8b7` (`show-rib-7-ospf` closed in `7d00034d54`) |
| `TestRIBFilterKindsAcceptOnlyTheirWords` | Done | `internal/component/bgp/plugin/register_rib_filter_kinds_test.go` (`TestRIBFilterKindsAcceptOnlyTheirWords`) | Extra unit test validating C-1 kinds |
| `show-rib-bgp-provider.ci` | Done | `test/plugin/show-rib-bgp-provider.ci` | PASS in `e78b5dc8b7` |
| `show-rib-bgp-provider-forked.ci` | Done | `test/plugin/show-rib-bgp-provider-forked.ci` | PASS in `e78b5dc8b7` |
| `show-rib-bgp-deleted-spellings.ci` | Done | `test/ui/show-rib-bgp-deleted-spellings.ci` | PASS in `e78b5dc8b7` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/command/` (`pipe_partition.go`, `provider_render_test.go`, `column_order.go`, `tail_judgment.go`, `declared.go`, `command_scope.go`, `pipe_records.go`, tests) | Done | Provider-line render/resolve/complete dispatch and tests (`e78b5dc8b7` and prior provider commits) |
| `internal/component/bgp/plugins/cmd/rib/` (`show_rib_provider.go`, `rib.go`, `yang/ze-rib-cmd.yang`, `provider_answer_test.go`, `show_bgp_rib_deleted_test.go`, `show_rib_provider_test.go`, deleted `rib_shape_test.go` and `pipe_operations_test.go`) | Done | `bgp` provider, hidden RPCs, answer declarations, deleted old commands (`e78b5dc8b7`) |
| `internal/component/bgp/plugins/cmd/peer/` (`summary.go`, `peer.go`, `rib_summary_show_rib_test.go`, `summary_test.go`, `peer_list_answer_test.go`, `peer_inspection_auth_test.go`) | Done | Canonical `fetchRIBSummary` dispatch and tests (`e78b5dc8b7`) |
| `internal/component/bgp/plugin/` (`register_rib_filter_kinds.go`, `register_rib_value_kinds.go`, `register_rib_filter_kinds_test.go`, `register_rib_provider_redirect_test.go`, `register_kinds_moved_test.go`) | Done | C-1 kinds, kept value kinds, deleted old redirect (`e78b5dc8b7`) |
| `internal/plugins/help/` (`help_ai.go`, `help_ai_show_rib_test.go`, `help_command_plugin_test.go`, `help_command_test.go`) | Done | `help ai` prose/examples and tests (`e78b5dc8b7`) |
| `internal/plugins/skills/` (`data/ze-diagnostics.md`, `data/ze-full.md`, `skills_show_rib_test.go`, `skills_test.go`) | Done | Bundled skills updated and tested (`e78b5dc8b7`) |
| `internal/plugins/meta/cmd/` (`help_rest_of_line_test.go`) | Done | Help tests updated (`e78b5dc8b7`) |
| `test/plugin/show-rib-bgp-provider.ci`, `test/plugin/show-rib-bgp-provider-forked.ci`, `test/ui/show-rib-bgp-deleted-spellings.ci`, converted `.ci` suites | Done | End-to-end live daemon functional coverage (`e78b5dc8b7`) |
| `docs/`, `features/bgp-protocol.md`, `website/data/command-equivalents.json`, `website/changes/fragments/show-rib-4-bgp-commands.md` | Done | Documentation, command equivalents, and operator news fragment |

### Audit Summary
- **Total items:** 45 (7 Task requirements, 15 ACs, 14 TDD tests, 9 file groups)
- **Done:** 45
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations: C-3 engine proxy on `request bgp rib query-routes`, optional `protocol` keyword leaf on `query-routes`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Make BGP's table a protocol provider of `show rib` (`show rib bgp` and `show rib \| limit protocol bgp`) answering all BGP keys, views, and shared views | functional + unit tests | `test/plugin/show-rib-bgp-provider.ci` (shorthand/pipe identity, D-3 envelope, `covering`/`longer`/`table`, C-1 kind refusals, `\| best`, `\| candidates`, `\| sent-received`, `\| hidden`, `\| ecmp`, `\| status`, `\| summary`, `\| totals`, `\| histogram`, `\| ndjson`, `\| reason`, `\| graph`, `\| table`, `\| resolve`, `\| adj-rib-in`); `TestBGPProviderRegistered`, `TestProviderQueryForwardsToQueryRoutes`, `TestBGPProviderAnswerDeclarationsReadOnTheLine` |
| Work identically when `bgp-rib` and `bgp-adj-rib-in` run in separate processes | functional test | `test/plugin/show-rib-bgp-provider-forked.ci` (asserts `process-mode: external` for both `bgp-rib` and `adj-rib-in` and identical JSON/table/resolve answers across the RPC boundary) |
| Delete `show bgp rib`, `show bgp rib rpf`, and `\| sent` with ordinary refusal and move BGP leftover-word redirect onto the `bgp` provider | functional + unit tests | `test/ui/show-rib-bgp-deleted-spellings.ci` (ordinary refusals naming no replacement, `rib` absent from `show bgp` completion, `request bgp rib provider-query` refused when typed, IP-first redirects `10` -> `\| limit prefix 10`, `256.` -> IP forms, `received` -> `\| received`); `TestShowBGPRibDeleted`, `TestBGPProviderLeftoverRedirect` |
| Keep `show bgp`, `show bgp peer`, and `show bgp \| summary` RIB counts working via `show rib \| limit protocol bgp \| status` and omitted when absent | unit + functional tests | `TestFetchRIBSummaryShowRib` (`internal/component/bgp/plugins/cmd/peer/rib_summary_show_rib_test.go`) and converted `show bgp` summary `.ci` tests |
| Convert `help ai`, bundled skills, meta tests, docs, demos, and website pages to `show rib bgp` / `show rib rpf` with no live `show bgp rib` survivors | unit tests + repo grep + doc checks | `TestHelpAINamesShowRib`, `internal/plugins/skills/skills_show_rib_test.go`, `git grep -l -w 'show bgp rib'` (zero non-survivor hits), `./le cli catalog check`, `./le cli dispatch check`, `./le cli grammar` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | Every in-scope deliverable and AC-1..AC-15 landed in `e78b5dc8b7` (rewording of the eight `## Design decisions` rows citing `show bgp rib` is explicitly out of scope per AC-10 and awaits Thomas's words via `decision-change`) | None |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-4-bgp-commands-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md` |
| `./le spec review check` | clean |
| Rounds | 2 (R1/R2 independent Review Gate CLEAN on `e78b5dc8b7`, plus inline closure `/ze-review` + `/ze-review-spec` pass CLEAN with 0 BLOCKER, 0 ISSUE, 0 NOTE) |
| Reviewer lenses used | wiring + top-down walkthrough, design-documents lens, removed-behavior audit, security + input validation + authorization, Go style pass (`ze-go-style.md`), spec completeness (`/ze-review-spec`), documentation drift |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | Inline closure review over `e78b5dc8b7` and closure files found 0 BLOCKER, 0 ISSUE, 0 NOTE (prior R1/R2 review gate on `e78b5dc8b7` already returned CLEAN) | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bgp/plugins/cmd/rib/show_rib_provider.go` | Yes | `-rw-r--r--@ 1 thomas staff 9315 17 Dec 05:11 internal/component/bgp/plugins/cmd/rib/show_rib_provider.go` |
| `internal/component/bgp/plugins/cmd/rib/show_rib_provider_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 24553 17 Dec 08:10 internal/component/bgp/plugins/cmd/rib/show_rib_provider_test.go` |
| `internal/component/bgp/plugins/cmd/rib/show_bgp_rib_deleted_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 7053 17 Dec 08:01 internal/component/bgp/plugins/cmd/rib/show_bgp_rib_deleted_test.go` |
| `internal/component/bgp/plugins/cmd/rib/provider_answer_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 8949 17 Dec 07:36 internal/component/bgp/plugins/cmd/rib/provider_answer_test.go` |
| `internal/component/bgp/plugin/register_rib_filter_kinds.go` | Yes | `-rw-r--r--@ 1 thomas staff 4010 17 Dec 05:10 internal/component/bgp/plugin/register_rib_filter_kinds.go` |
| `internal/component/bgp/plugin/register_rib_filter_kinds_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 2196 17 Dec 05:13 internal/component/bgp/plugin/register_rib_filter_kinds_test.go` |
| `internal/component/bgp/plugin/register_rib_provider_redirect_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 11631 17 Dec 08:40 internal/component/bgp/plugin/register_rib_provider_redirect_test.go` |
| `internal/component/bgp/plugins/cmd/peer/rib_summary_show_rib_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 7721 17 Dec 07:40 internal/component/bgp/plugins/cmd/peer/rib_summary_show_rib_test.go` |
| `internal/plugins/help/help_ai_show_rib_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3162 17 Dec 17:23 internal/plugins/help/help_ai_show_rib_test.go` |
| `internal/plugins/skills/skills_show_rib_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3174 17 Dec 05:28 internal/plugins/skills/skills_show_rib_test.go` |
| `test/plugin/show-rib-bgp-provider.ci` | Yes | `-rw-r--r--@ 1 thomas staff 10138 17 Dec 20:45 test/plugin/show-rib-bgp-provider.ci` |
| `test/plugin/show-rib-bgp-provider-forked.ci` | Yes | `-rw-r--r--@ 1 thomas staff 8136 17 Dec 20:45 test/plugin/show-rib-bgp-provider-forked.ci` |
| `test/ui/show-rib-bgp-deleted-spellings.ci` | Yes | `-rw-r--r--@ 1 thomas staff 6490 17 Dec 20:50 test/ui/show-rib-bgp-deleted-spellings.ci` |
| `website/changes/fragments/show-rib-4-bgp-commands.md` | Yes | Created in this closure |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `bgp` provider registered once with hidden RPC `request bgp rib provider-query`; `show rib bgp` and `show rib \| limit protocol bgp` give identical JSON | `show_rib_provider.go` (`ribProvider`), `rib.go` (`init`); `TestBGPProviderRegistered` (`show_rib_provider_test.go`), `show-rib-bgp-provider.ci` (PASS in `e78b5dc8b7`) |
| AC-2 | All 10 BGP `\| limit` keys + shared keys declared with kinds; C-1 kinds accept only their enumerated words | `show_rib_provider.go` (`ribProviderKeys`), `register_rib_filter_kinds.go` (`checkBGPOrigin`, `checkRPKIValidationState`, `checkBGPStale`); `TestRIBFilterKindsAcceptOnlyTheirWords` (`register_rib_filter_kinds_test.go`), `show-rib-bgp-provider.ci` (PASS) |
| AC-3 | All BGP views, Adj-RIB-In views, `\| hidden`, `\| ecmp`, `\| totals`, `\| histogram` declared and answered | `show_rib_provider.go` (`ribProviderViews`), `rib.go` (`forwardRibRoutes`); `show-rib-bgp-provider.ci` (PASS) |
| AC-4 | `show rib bgp \| sent` gets ordinary unknown-view refusal naming no replacement | `show_rib_provider.go` (`ribProviderViews` omits `sent`); `TestShowBGPRibDeleted` (`show_bgp_rib_deleted_test.go`), `show-rib-bgp-deleted-spellings.ci` (PASS) |
| AC-5 | `show bgp rib` and `show bgp rib rpf` deleted from YANG/RPC/selector/completion with ordinary refusal | `ze-rib-cmd.yang`, `rib.go`; `TestShowBGPRibDeleted` (`show_bgp_rib_deleted_test.go`), `show-rib-bgp-deleted-spellings.ci` (PASS) |
| AC-6 | Leftover words after `show rib bgp` get IP-first redirect fixes (`10` -> `\| limit prefix 10`, `256.` -> IP forms, `received` -> `\| received`) | `show_rib_provider.go` (`ribProviderRedirect`), `register_rib_value_kinds.go` (`checkMistypedIPForm`, `mistypedIPForm`); `TestBGPProviderLeftoverRedirect` (`register_rib_provider_redirect_test.go`), `show-rib-bgp-deleted-spellings.ci` (PASS) |
| AC-7 | `fetchRIBSummary` dispatches canonical `show rib \| limit protocol bgp ... \| status` and omits counts when absent | `summary.go` (`ribStatusCommand`, `ribStatusLine`, `fetchRIBSummary`); `TestFetchRIBSummaryShowRib` (`rib_summary_show_rib_test.go`, PASS) |
| AC-8 | `help ai`, bundled skills, and `meta/cmd` tests name `show rib bgp`, `show rib bmp`, `show rib rpf` with `\| limit` before views and no `\| sent` | `help_ai.go` (`printRIBPipeline`, `printRecipes`, `printCommonErrors`), `ze-diagnostics.md`, `ze-full.md`; `TestHelpAINamesShowRib` (`help_ai_show_rib_test.go`), `skills_show_rib_test.go` (PASS) |
| AC-9 | Forked `bgp-rib` and `bgp-adj-rib-in` answer identical JSON/table/resolve across RPC | `show-rib-bgp-provider-forked.ci` (verifies `process-mode: external` for both plugins, PASS) |
| AC-10 | No live `show bgp rib` outside permitted survivors | `git grep -l -w 'show bgp rib'` returned only the 8 `## Design decisions` rows, YANG revisions, negative-assertion tests, history records/audits/testdata, `third_party/`, open `show-rib` specs, and news fragments |
| AC-11 | Received BGP row follows 14-key provider row contract with nested `attributes` and envelope counters | `show-rib-bgp-provider.ci` and `show-rib-bgp-provider-forked.ci` (PASS) |
| AC-12 | `\| limit covering` and `\| limit longer` narrow BGP rows | `show-rib-bgp-provider.ci` (PASS) |
| AC-13 | Zero retired `best-peer` / `best-path` keys, fields, envelopes, or columns in Spec 4 directories | `git grep -n 'best-peer\|best-path'` across Spec 4 dirs returned only RFC 4271 "best-path" prose descriptions and negative-assertion comments/tests |
| AC-14 | `request bgp rib provider-query` (engine-side) and `request bgp rib query-routes` (`bgp-rib` + C-3 proxy) distinct; `forwardRibRoutes` forwards via `ForwardToPlugin` to `query-routes` | `rib.go` (`cmdRibProviderQuery`, `cmdRibQueryRoutes`, `init`, `positionalCommands`, `forwardRibRoutes`), `ze-rib-cmd.yang` (`provider-query`, `query-routes`), `wire-methods.snapshot`; `TestBGPProviderRegistered`, `TestProviderQueryForwardsToQueryRoutes`, `show-rib-bgp-deleted-spellings.ci` (PASS) |
| AC-15 | Provider-line `\| table`, `\| resolve`, and Tab read `request bgp rib provider-query` declarations via `pipePartition.renderCommand` with no fallback | `pipe_partition.go` (`pipePartition.renderCommand`, `pipePartition.renderStyle`, `partitionPipeChainWith`), `rib.go` (`registerProviderAnswer`); `TestProviderLineRendersByHiddenCommand`, `TestProviderLineCompletesByHiddenCommand`, `TestBGPProviderAnswerDeclarationsReadOnTheLine`, `TestOSPFRibFastRerouteResolveNamesBackup`, `show-rib-bgp-provider.ci` (PASS) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show rib bgp \| limit peer <peer> \| received` (and all views/keys/envelope/`\| table`/`\| resolve`) | `test/plugin/show-rib-bgp-provider.ci` | Yes (read file in full: boots live daemon with `bgp-rib`, `bgp-adj-rib-in`, `rib`, real BGP peer sending 3 routes, asserts all views, C-1 kind refusals, envelope counters, `\| table`, `\| resolve`) |
| `show bgp rib`, `show bgp rib rpf ...`, `show rib bgp \| sent`, `show rib bgp member-a`, `request bgp rib provider-query` | `test/ui/show-rib-bgp-deleted-spellings.ci` | Yes (read file in full: boots live daemon over SSH, asserts ordinary refusals, completion omission, IP-first leftover redirects, hidden RPC refusal) |
| Forked `bgp-rib` and `bgp-adj-rib-in` (`process separate`) | `test/plugin/show-rib-bgp-provider-forked.ci` | Yes (read file in full: verifies `process-mode: external` and full view/row/table/resolve parity across process boundary) |
| `show bgp \| summary` via `fetchRIBSummary` | Converted `show bgp` summary `.ci` tests + `TestFetchRIBSummaryShowRib` (`internal/component/bgp/plugins/cmd/peer/rib_summary_show_rib_test.go`) | Yes (`summary.go`, `ribStatusLine` and `fetchRIBSummary` dispatch `show rib \| limit protocol bgp ... \| status` and omit counts on absence) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Shared implementation commit `e78b5dc8b7` landed children 4, 5, 6, 11, 12, 13, and 14 atomically; `show-rib-bgp-provider.ci` and `show-rib-bgp-provider-forked.ci` pass |
| A-2 | confirmed | Child 6 landed in `e78b5dc8b7` and closed in `72bb4976fc`; `git grep -l -w 'show bgp rib'` shows zero live BMP senders |
| A-3 | confirmed | `git grep -l -w 'show bgp rib'` shows only permitted AC-10 survivors; `./le cli dispatch check`, `./le cli catalog check`, `./le cli grammar` passed on `e78b5dc8b7` |
| A-4 | confirmed | `TestBGPProviderRegistered` (`show_rib_provider_test.go`) passes and live daemon boots cleanly in `show-rib-bgp-provider.ci` with zero view/protocol collisions |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 1. Feature declaration (`features/bgp-protocol.md`) | `git show e78b5dc8b7 -- features/bgp-protocol.md` updated verification row citing `cmd/rib/show_rib_provider.go`; `./le feature report` shows `bgp-protocol` experimental | Yes |
| 2, 5, 7, 8, 9, 10, 13, 14. Config syntax / Plugin / Wire format / SDK / RFC / Test infra / Route metadata / Metrics | No config leaf, plugin, wire format, SDK, RFC behavior, test infra, or metric changed by Spec 4 (`git show --name-status e78b5dc8b7` over Spec 4 subsystems); route metadata is child 5 | Yes |
| 3, 6, 11, 17. CLI reference, guide, daemon comparison, examples | `git show e78b5dc8b7 -- docs/guide/command-reference.md docs/guide/cli.md website/data/command-equivalents.json` updated all entries to `show rib` / `show rib bgp` / `show rib rpf`; `git grep -l -w 'show bgp rib'` finds zero live doc/website hits | Yes |
| 4, 12. API/RPC & internal architecture (`docs/architecture/api/commands.md`, `docs/architecture/cli/output-and-pipes.md`, `docs/architecture/cli/command-completion.md`, `internal/component/bgp/plugins/cmd/README.md`) | `git show e78b5dc8b7` updated prose, `cmd/README.md` (`rib` package entry), and `output-and-pipes.md` ("One command for many protocols: protocol providers") with source anchor `internal/component/command/pipe_partition.go -- partitionPipeChain, pipePartition.renderCommand, pipePartition.renderStyle`; `./le spec design check` -> `ready to present`; 8 `## Design decisions` rows untouched per AC-10 | Yes |
| 15, 16. Plugin inventory & source anchors (`docs/features/plugins.md`, `./le spec citation anchors`, `./le doc check all`) | `docs/features/plugins.md` updated in `e78b5dc8b7`; `./le doc check all` verified 574 YANG commands, 0 command-usage violations, 0 broken Spec 4 source anchors, and 3189/3189 digest anchors | Yes |
