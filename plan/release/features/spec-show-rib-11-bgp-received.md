# Spec: show-rib-11-bgp-received

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-1-command-providers` (provider partition, so `show rib bgp \| adj-rib-in` reaches the `bgp` provider), `spec-show-rib-2-plugin-declaration` (provider dispatch, canonical-line authorization), `spec-show-rib-3-sysrib` (the `show rib` selector, the shared keys and views, envelope rules E-1..E-5). Lands in one implementation commit with `spec-show-rib-4-bgp-commands` (it deletes `show bgp rib` and routes `\| adj-rib-in` and `\| pre-policy` to `bgp-adj-rib-in` through `request bgp rib provider-query`, its D-1), `spec-show-rib-5-bgp-rib` (`request bgp rib query-routes` and the BGP row), `spec-show-rib-6-bmp`, `spec-show-rib-12-bgp-product-senders`, `spec-show-rib-13-bgp-tooling-senders` and `spec-show-rib-14-bgp-example-rename` (A-1). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | 3 of 3 (closure ready) |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 11 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. The main session split this child off child 4 on 2026-12-15, because one spec could not carry the reading its directories owe. Child 4 deletes `show bgp rib` and makes BGP's table the `bgp` provider of `show rib`, whose hidden engine-side RPC `request bgp rib provider-query` routes `| adj-rib-in` and `| pre-policy` to `bgp-adj-rib-in` as `forwardRibRoutes` does today (child 4 D-1). This child converts what `bgp-adj-rib-in` and the BGP reactor say and send about that command: every refusal and doctor fix of `bgp-adj-rib-in` names `ze show rib bgp ...` with every `| limit` before the view, every fix it names runs as written, every refusal of its views names a problem, a why and a fix, its views answer every shared `| limit` key of `show rib`, `table` (R8 of the set review), `longer` and `next-hop` included, as child 5's C-8 makes the injected protocol rows do (C-1), the rows its two views answer on `show rib bgp` follow the row rules of `show rib` (child 3 E-1..E-5, R3: one flat row per path, every core key present, `null` where the store holds no value), and the reactor's refusal fix, comments and tests use `show rib bgp`, `| advertised` in place of the deleted `| sent`, `bgp-rib`'s hidden command `request bgp rib query-routes` in place of its plugin command `show bgp rib`, and the BGP row of child 5. `bgp-adj-rib-in`'s answer of a route's RFC 6811 state for `| limit rpki` is child 5's (its C-6), not this child's. Two rulings since the approval bind it. Ruling 2 (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed: "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move"): nothing in these directories names or recognises a former spelling. Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT"): no migration is owed.

| Text or sender today | Where | After this child |
|----------------------|-------|------------------|
| `ze show bgp rib \| pre-policy \| limit peer <peer> \| limit family <afi/safi>` and every other refusal fix of the Adj-RIB-In views | `bgp-adj-rib-in` hidden commands | `ze show rib bgp \| limit peer <peer> \| limit family <afi/safi> \| pre-policy`: `show rib bgp`, every `\| limit` before the view |
| `ze show bgp rib \| adj-rib-in`, `ze show bgp rib \| adj-rib-in \| status` | `bgp-adj-rib-in` doctor codes and replay failures | `ze show rib bgp \| adj-rib-in`, `ze show rib bgp \| adj-rib-in \| status` |
| `ze show bgp rib` | reactor refusal of a selected local route that differs from its admission | `ze show rib bgp` |
| `show bgp rib \| sent \| limit peer <p>` dispatched by reactor tests; `show bgp rib` sent to `bgp-rib` as a plugin command | reactor tests | `show rib bgp \| limit peer <p> \| advertised`; `request bgp rib query-routes` with `\| limit peer <p>` and `\| advertised` |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`.
  -> Constraint: a plugin can run in another process; `bgp-adj-rib-in` is reached only through the dispatcher's forward, as today ("A plugin can run in another process").
  -> Constraint: every message a user sees names the problem, why, and the exact fix ("One schema, one command registry, every interface").
- [ ] `internal/component/bgp/plugins/adj_rib_in/README.md`, `internal/component/bgp/README.md`, `docs/architecture/bgp/README.md`.
  -> Constraint: `bgp-adj-rib-in` owns received storage, pre-policy storage and their views, never best-path selection; the reactor owns the FSM and the wire, never RIB state.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - "Opt-in original received routes", "Validation eligibility", "Declared grammar of the RIB and Adj-RIB-In requests", "The longest-match read".
  -> Constraint: the pre-policy view takes `| limit peer`, `asn`, `family`, `exact`, selects peers through `readPeerLimit`, and refuses a line whose filters admit no watched peer; the hidden query commands are reached only through the RIB command proxy, which hands them no word.
- [ ] `plan/release/features/spec-show-rib-4-bgp-commands.md` D-1, D-3 and AC-3; `spec-show-rib-5-bgp-rib` C-1, C-2, C-6 and AC-6.
  -> Constraint: `| adj-rib-in` and `| pre-policy` reach `bgp-adj-rib-in`'s hidden commands, whose names stay; operator texts show `show rib bgp ...` with every `| limit` before every view.
  -> Constraint: `bgp-rib`'s plugin command is `request bgp rib query-routes`; `peer`, `direction` and the stale marks of a BGP row sit under `attributes`; `| sent` is gone.

**Key insights:**
- The hidden `bgp-adj-rib-in` commands keep their names and their forward (child 4 D-1); their texts, their refusals, their row shape, the shared `| limit` keys they answer and their readers change here.
- Every fix `bgp-adj-rib-in` names today puts `| limit` after the view; a converted fix is a line the operator can run (umbrella I-6), so each one is proven by parsing it through the `show rib` declaration.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib.go` - `commandDecls` declares the hidden plumbing `request bgp adj-rib-in query-routes`, `query-pre-policy`, `query-status` (comment: "Plugin-to-plugin plumbing for `show bgp rib | adj-rib-in`"); `OnExecuteCommand` refuses positional arguments on `query-pre-policy` with problem "show bgp rib | pre-policy does not take positional arguments" and fix `ze show bgp rib | pre-policy | limit peer <peer> | limit family <afi/safi>`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` - `parseAdjRIBInQueryPipes` accepts the `| limit` keys `peer`, `asn`, `family`, `prefix`, `exact`, `covering`, `longest-match` and refuses any other key as "unsupported Adj-RIB-In limit key" with fix `ze show bgp rib | adj-rib-in | limit peer <peer> | limit family <afi/safi>`; its family, prefix, covering, longest-match, `| first`, `| last` and `| match` refusals name `ze show bgp rib | adj-rib-in | ...`; a pipe operation named `peer`, `family`, `prefix`, `exact` or `covering` is refused as "filter ... moved under | limit" with fix `ze show bgp rib | adj-rib-in | limit <name> <value>`; `readPeerLimit` builds `ze show bgp rib | <view> | limit asn 65001` and `ze show bgp rib | <view> | limit peer <peer>`; `adjRIBInStatusLimits` refuses a route operation on `| status` with fix `ze show bgp rib | adj-rib-in | status`; `queryStatus` reads the default selector's value as `| limit prefix`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go` - `readPrePolicySelection`: `prePolicyFix` is `ze show bgp rib | pre-policy | limit peer <peer> | limit family <afi/safi>`; the keys are `peer`, `asn`, `family`, `exact`; an unknown family, an invalid `exact` prefix, a repeated key and an unknown pipe operation are refused by `fmt.Errorf` with no why and no fix; `| first`, `| last`, `| match` refusals and the "pre-policy filter ... moved under | limit" refusal name `ze show bgp rib | pre-policy | ...`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/register_doctor_codes.go` - `fixShowAdjRIBIn` is `ze show bgp rib | adj-rib-in`, and the remedy prose of `doctor-bgp-adj-rib-in-nlri-key-failed` names it; `replay_failure_decls.go` - `fixShowAdjRIBInStatus` is `ze show bgp rib | adj-rib-in | status`.
- [ ] `internal/component/bgp/plugins/adj_rib_in` tests - `answerOf` (`rib_shape_test.go`) parses a chain with `command.ReadDispatchLine` and `command.ProcessPipesDefaultFormatChecked` through "the unified `show bgp rib` declaration" and hands the declared operations to `handleCommand(cmdAdjRIBInQueryRoutes, ...)`; `rib_shape_test.go` and `rfc7947_filtered_test.go` drive `show bgp rib | adj-rib-in ...`; `adj_rib_in_stage3_test.go`, `pre_policy_limit_asn_test.go`, `rib_limit_asn_test.go` assert fixes beginning `ze show bgp rib | ...`; comments in `adj_rib_in_longest_match_test.go`, `nlri_hex_test.go`, `rib_validation_unversioned_test.go` name `show bgp rib`.
- [ ] `internal/component/bgp/reactor/selected_origin.go` - `selectOrigin` refuses a selected local route whose native NLRI differs from its admission with fix `ze show bgp rib`.
- [ ] `internal/component/bgp/reactor/import_observation.go` - the comment of `importSessionOf` names `show bgp rib | pre-policy | limit asn`; `import_observation_test.go` the same.
- [ ] `internal/component/bgp/reactor/llgr_lifecycle_writer_test.go` - `llgrWriterDispatch` dispatches an operator line through `Dispatcher.Dispatch`; `llgrWriterRoutes` sends `show bgp rib | <direction> | limit peer <peer>` and reads `prefix` and a top-level `stale-level`; callers pass `received` and `sent` (`llgr_down_writer_test.go`, `llgr_lifecycle_writer_test.go`).
- [ ] `internal/component/bgp/reactor/reactor_readvertise_selected_test.go` - `showSentRowsForPeer` dispatches `show bgp rib | sent | limit peer <p>` and reads `attributes.next-hop`; comments name `show bgp rib sent`.
- [ ] `internal/component/bgp/reactor/bound_legacy_wire_test.go` - `ribCount` sends `bgp-rib` the plugin command `show bgp rib` with the arguments `<direction> peer <name> count`, `sent` among the directions; `relay_recovery_test.go` sends it with pipes `| sent | limit peer <p>` and reads `peer` and `direction` at the top of each row.

**Behavior to preserve:**
- The hidden `bgp-adj-rib-in` commands, their names, their answers and every key they support today; the forward from `bgp-cmd-rib` (child 4 D-1).
- Every refusal keeps its problem and its why; only the spelling its fix names changes, and a refusal that had no why or fix gains them.
- Each converted reactor test proves what it proved before.

**Behavior to change:**
- Every fix and every problem text in these directories names `show rib bgp ...`, with every `| limit` before the view, and runs as written.
- Every refusal of the pre-policy view names a problem, a why and a fix.
- `bgp-adj-rib-in`'s Adj-RIB-In and pre-policy views accept every shared `| limit` key of `show rib`: `family`, `longest-match`, `exact`, `covering`, `longer`, `prefix`, `next-hop`, `table` (R8; C-1). The Adj-RIB-In view gains `longer`, `next-hop` and `table`; the pre-policy view, which takes `peer`, `asn`, `family`, `exact` today, gains `longest-match`, `covering`, `longer`, `prefix`, `next-hop` and `table`. Both also answer BGP's keys whose fact they hold (C-1, AC-16).
- A pipe operation named `peer`, `family`, `prefix`, `exact` or `covering` is no longer recognised as a former single-key filter "moved under | limit" (Ruling 2; C-2).
- `selected` on an Adj-RIB-In row is `bgp-rib`'s answer, asked in one batch after the walk; pre-policy rows carry `selected`, `hidden` and `hidden-reason` as JSON `null` (C-3).
- The `path`, `regexp`, `community` and `origin` predicates move from `bgp-rib` to the core leaves `aspathmatch` and `attrmatch`, and the `community-list` and `as-path-list` filters to `internal/component/bgp/ribinspect`; `bgp-adj-rib-in` reads the configured `policy` root as `bgp-rib` does (C-4).
- The reactor tests read BGP's table through `show rib bgp` or `request bgp rib query-routes`, with `| advertised` and the child 5 row.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Hidden plugin-to-plugin plumbing commands | `internal/component/bgp/plugins/adj_rib_in/rib.go` `commandDecls`; `pluginserver.Dispatcher.ForwardToPlugin` | `bgp-cmd-rib` forwards `\| adj-rib-in`, `\| pre-policy` and their `\| status` to them | Kept as they are: child 4's `request bgp rib provider-query` forwards to them by the same names (child 4 D-1) |
| Adj-RIB-In query parsing | `rib_commands.go` `parseAdjRIBInQueryPipes`, `readPeerLimit`, `adjRIBInStatusLimits`; `pre_policy_view.go` `readPrePolicySelection` | Reads the declared operations, refuses with problem, why and fix (pre-policy partly with a bare error) | Extended: the fixes name `show rib bgp`, every pre-policy refusal gets its why and fix, every shared `\| limit` key is read (C-1), the "moved under \| limit" branches are deleted (C-2) |
| Operator errors | `internal/core/opererr` `New`, `Wrap` | Problem, why, fix | Used unchanged |
| Adj-RIB-In row map | `rib_commands.go` `queryRoutes` (the `routeMap` of `address`, `family`, `prefix`, `key`, `nhop-hex`, `attr-hex`, `nlri-hex`, `seq-index`, `peer-owner`, `connection-id`, `validation-state`, `ineligible`, `filtered`, `peer`, `path-id`, `attributes`) | Writes one flat row per stored path with the store's fields at the top | Extended: the core keys at the top, the store's fields under `attributes` (AC-12) |
| Pre-policy row writer | `pre_policy_view.go` `snapshot`, `show` (rib-storage-design.md, "Opt-in original received routes") | Writes the pre-policy rows, `coverage` and `selection-totals` | Extended: the core keys at the top, the store's fields under `attributes`; `coverage` and `selection-totals` kept as objects (AC-13) |
| Attribute decoding | `rib_commands.go` `decodeRawRouteAttributes` | Decodes the next hop and the path attributes of a stored route into `attributes` | Used: the source of core `next-hop` and `metric`, and of the facts the BGP keys filter on (AC-16) |
| Envelope and row rules | Child 3 (`spec-show-rib-3-sysrib`) E-1..E-5 | Do not exist before child 3 | Used: the envelope, the counters `routes-total` and `prefixes-total`, and the core keys every row carries |
| Routing-table value kind | Child 3 (`routing-table`, R8) | Does not exist before child 3 | Used: validates `\| limit table` before dispatch |
| Doctor codes and replay failure declarations | `register_doctor_codes.go`, `replay_failure_decls.go` | Name the command an operator runs to inspect stored routes | Their fix constants and remedy prose converted |
| `show rib` declaration and provider partition | Children 1, 3, 4 | Do not exist before them | Used: `answerOf` and the fix test parse through them |
| BGP row and hidden query command | Child 5 (`request bgp rib query-routes`, C-2 `attributes`) | Do not exist before child 5 | Used by the converted reactor tests |
| RFC 6811 state answer of the receive store | Child 5 C-6, AC-12 | Child 5 adds it | Does not apply: child 5's change in this directory, not duplicated here |
| AS-path predicates | `internal/core/bgp/aspathmatch` `ParsePattern`, `Pattern.Matches`, `CompileRegexp`; `bgp-rib` `rib_pipeline.go` `newPathFilter`, `rib_pipeline_predicate.go` `asPathRegexpMatch` | `bgp-rib`'s `\| limit path` matches through `Pattern.Matches`; `\| limit regexp` compiles through `CompileRegexp` and formats the AS path itself in `asPathRegexpMatch` | Extended: `aspathmatch` gains the regexp match over an AS path; `bgp-rib` and `bgp-adj-rib-in` both call it, `asPathRegexpMatch` deleted (C-4) |
| COMMUNITIES membership and ORIGIN match | `bgp-rib` `rib_pipeline.go` `newCommunityFilter`, `poolContainsCommunity`; child 5 C-6 (`origin`) | `bgp-rib` tests a stored COMMUNITIES value for one community; child 5 adds the ORIGIN filter | Replaced: one new core leaf `internal/core/bgp/attrmatch` holds both tests; `bgp-rib`'s filters, child 5's `origin` filter and `bgp-adj-rib-in` call it, `poolContainsCommunity` deleted (C-4) |
| Configured-list inspection filters | `bgp-rib` `rib_pipeline_policy.go` `bindInspectionPolicies`, `unknownInspectionListRefusal`, `inspectionRun.matches`, `inspectionFilter`; `policy.CompileWhen`, `policychain.MatchConditions`, `policyview.View` | `\| limit community-list` and `as-path-list` compile the named configured list and judge each route through a policy view of its attributes; an unknown name is refused listing the names held | Moved: into `internal/component/bgp/ribinspect`, called by `bgp-rib` and `bgp-adj-rib-in`; `bgp-rib` keeps only the call (C-4) |
| Configured policy lists in a RIB plugin | `bgp-rib` `register.go` `ConfigReads`; `plugin/server` `joinConfigReads`; `config_tx.go` `parseRIBConfigSections` (`policy.RegistryFromSection`); `rib.go` `inspectionPolicy` | `bgp-rib` receives the `policy` root it does not own, parses it per transaction and stores the registry atomically for its walks | Used as the pattern: `bgp-adj-rib-in` declares the same `ConfigReads` entry and parses and installs the registry in its `sdk.NewConfigTx` transaction (C-4) |
| Cross-plugin batch question between the RIB stores | `internal/core/bgp/ribevents` `gate_remote.go` `EligibilityQuery`, `EligibilityBatchMax`, `GateLookupTimeout`, `GateDispatch`, `askGateChunk` | `bgp-rib` asks the receive store's eligibility command in batches through command dispatch, internal or forked, writing `false` on a failure (fail closed for selection) | Pattern followed in the other direction for `selected`: the same dispatch, batching and timeout, but every failure returned as an error and the whole answer refused, never `false` (C-3) |
| Declared grammar of a hidden plugin-to-plugin command that reads a JSON word | `docs/architecture/plugin/rib-storage-design.md`, "Declared grammar of the RIB and Adj-RIB-In requests"; `ze-rib-cmd.yang` `request bgp adj-rib-in eligibility` (`ze:hidden`, `leaf query`, length `1..16777216`) and its `request bgp rib` sibling `flowspec-gate`; `internal/component/bgp/plugins/cmd/rib` `positionalCommands`, `positionalArgs`; `plugin/server` `dispatchCommandArgsResponse` | Each `request bgp rib` and `request bgp adj-rib-in` command whose handler reads words declares them as leaves of its node, a JSON payload with a 16 MiB length (an undeclared string is capped at 1024 bytes); `bgp-cmd-rib`'s builtin proxy serves the node, and the dispatcher judges a sender's pre-split words (`DispatchCommandArgs`) against the node of the name sent | Pattern followed: `request bgp rib query-selected` is declared as `request bgp adj-rib-in eligibility` is, a hidden node under `request bgp rib` with its batch word as `leaf query` of length `1..16777216` and a `positionalCommands` entry; the section's text names it (C-3, AC-11) |
| BGP's selection | Child 5 C-7 (winner and multipath siblings `selected`) | `bgp-rib` records which paths its election chose | Used: `request bgp rib query-selected` answers from it (C-3) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | No new call path: `bgp-adj-rib-in` stays reached through `ForwardToPlugin`; the texts it returns cross the boundary as values; AC-7 proves forked and internal alike |
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "Every message a user sees names the problem, why, and the exact fix" | agrees | Every fix is converted to a living spelling and proven to parse (AC-3); every pre-policy refusal gains its why and fix (AC-1) |
| `docs/architecture/plugin/rib-storage-design.md` | Opt-in original received routes | `internal/component/bgp/plugins/adj_rib_in` (primary design document) | "A line selects its peers once." | agrees | The pre-policy view keeps its keys and its one peer selection; `table` is added (C-1) and the section's spellings are converted (AC-11) |
| `docs/architecture/plugin/rib-storage-design.md` | Declared grammar of the RIB and Adj-RIB-In requests | `internal/component/bgp/plugins/adj_rib_in` (primary design document) | "the hidden query commands are reached only from `show bgp rib`" | departs | They are reached only from the `bgp` provider's `request bgp rib provider-query` (child 4 D-1), which still hands them no word; the sentence is edited to say so (AC-11) |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` (primary design document) | "The RIB owes no order between different prefixes it sends together" | agrees | No wire emission change |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` (`// Design:` page) | "Every engine operation names the message it carries" | agrees | No engine operation is added; the hidden commands keep their names |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery change |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "a plugin that only an optional dependency edge loads" | agrees | No boot dependency change |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No bus grant change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` (`// Design:` page) | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain change; the reactor's selected-origin check changes only its fix text (AC-8) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | `bgp-adj-rib-in` and BGP keep their boot role; only texts and views change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No mandatory-entry change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "ze keeps only the management plane running" | agrees | No boot-failure change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Keep existing plugin failure handling" | agrees | No failure-handling change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor locking change; the reactor changes one fix text, comments and tests |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbour retry change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall change |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No arbitration change; `\| limit table` on the Adj-RIB-In views reads BGP's table name `default` and touches no routing table |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | The Adj-RIB-In views stay read commands under the canonical `show rib` line (child 2) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` (`// Design:` page) | "The pipe wins: a command path names the subject and stops" | agrees | The Adj-RIB-In and pre-policy scopes stay views of `show rib bgp`; every converted fix names them as pipes; the views answer every `\| limit` key the line declares whose fact the store holds (C-1, AC-15, AC-16). Two declared keys are refused on a view: `\| limit stale` on `\| adj-rib-in` and `\| pre-policy`, and `\| limit rpki` on `\| pre-policy` (C-1, AC-16). The forbids clause "refusing a pipe a command declares" does not reach them, read as this page reads it: the clause bars refusing a declared pipe in favour of a path word or an argument, the subject of the audits it cites, and the 2026-12-12 row on this page ("`\| limit` is pre-processing") states that "The pipe wins" holds while a declared `\| limit` is refused in a position where it cannot narrow the command's data, "the `\| limit` is accepted where it narrows the command's data, and the refusal names that line". These two refusals have that shape: the key stays declared and is answered on `show rib bgp \| ... \| received`, whose data holds the fact (`bgp-rib`'s stale level, and the RFC 6811 state child 5 C-6 reads); the refused view's data holds no such fact, so narrowing by it would answer no rows, a silently wrong value; and the refusal's one fix is the living pipe line on the view that answers (`ze show rib bgp \| limit stale gr \| received`, `ze show rib bgp \| limit rpki invalid \| received`), never a subcommand or an argument |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it" | agrees | `bgp-adj-rib-in` keeps answering `\| first`, `\| last`, `\| match`, `\| count`, `\| status` over its own data in the generic data format |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | No graceful-restart storage change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No renderer change: the envelope's scalar counters (`routes-total`, `prefixes-total`) render as the key-value block above, and the pre-policy envelope's objects `coverage` and `selection-totals` and the `routes` list render below under their own headings (AC-13) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No peer view change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Each operational subject owns one rich, logically nested data tree" | agrees | The Adj-RIB-In copy stays behind its view of the one `show rib` subject, never in bare `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | Every narrowing these views take, `table` included, is a `\| limit <key> <value>`; the single-key pipe names `peer`, `family`, `prefix`, `exact`, `covering` lose their recogniser (C-2) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | The Adj-RIB-In answers stay lists of flat rows; the store's identity fields move under `attributes` (AC-12) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | No peer-row command changes; the Adj-RIB-In route rows keep `peer` and `address` with their meanings, under `attributes` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Uniform route payload shape and pipe lookup: Nest `show bgp rib` path attributes under `attributes` to match `show bgp rib best` uniformly (separating route metadata from BGP path attributes on both commands), and teach pipe operators (`display`, `where`, `resolve`, `origin`) nested attribute lookup." | departs | The nesting under `attributes` and the nested pipe lookup stay. The separation does not: the store's own route metadata (`peer`, `address`, `path-id`, `key`, `seq-index`, the hex carriers, the validation and filter marks) moves under `attributes` beside the path attributes, and the facts every protocol shares become the core keys at the top of the row, as child 5 C-2 (Option A, Thomas 2026-12-15) decides for BGP's rows (AC-12, AC-13; Documents departed from) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Every command that has `\| limit` keys declares one default selector" | agrees | The selector is `show rib`'s (child 3); `queryStatus` still receives its value as a `\| limit` operation and its comment is converted |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "When the one word typed after a command names a view that command registers" | agrees | `show rib bgp adj-rib-in` runs as `show rib bgp \| adj-rib-in` by child 1's rewrite; the fixes name the pipe form |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "A word left over after a command's declared grammar" | agrees | Positional words on `\| pre-policy` keep their refusal, now with a fix naming the `\| limit` form on `show rib bgp` (AC-1) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | `\| limit table` is judged by the `routing-table` kind before dispatch (AC-5) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | The Adj-RIB-In views keep refusing a family the registry does not hold; their fix names `ipv4/unicast` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | No fix or comment names `show bgp rib`, and the "moved under \| limit" recogniser of the former single-key filters is deleted (C-2, AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | `adj-rib-in` and `pre-policy` are no child word of `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "A configured object whose name is the word of a child command" | agrees | No configured-object warning change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | The Adj-RIB-In views keep `longest-match`, `exact` and `prefix` as the IP keys this row defines; the selector itself is child 3's and child 4's |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "`\| limit` is pre-processing" | agrees | Every converted fix puts its `\| limit` before the view (AC-1, AC-3) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "The BGP peers are their own subject, `show bgp peer`" | agrees | No peer subject change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "`show bgp peer` answers the peer rows themselves" | agrees | No peer row change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "`show bgp \| summary` answers the BGP summary" | agrees | No summary change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | No summary change |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No history change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` (anchored) | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | No config display change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Everything on the bus is a participant named by its configuration path" | agrees | No bus participant change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "A `send > to` list written on a participant replaces the destinations" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "A `receive > from` list limits who may address a participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "A send and a receive allow-list of message names" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | No bus filter change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "The bus does not arbitrate between participants" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "One display shows every registered default beside what the operator wrote" | agrees | No bus display change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "An origin NLRI that carries an explicit `path-information`" | agrees | No rail selection change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "The dissemination role graph is compiled once per input generation" | agrees | No role graph change |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` (anchored) | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | No declaration change; `bgp-adj-rib-in`'s command declarations stay pure values |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in` (anchored) | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting change; an Adj-RIB-In row's `hidden-reason` reads the facts the store already holds |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` (`// Design:` page) | "store the hash of the yang we pre-compiled" | agrees | No YANG change in this child |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No YANG change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "follow shell key conventions" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "The settings a client gives feature X" | agrees | No client setting change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "The adoption offer is by identity (account and origin)" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "Adopting requires the `config set` permission" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "Only the sessions of the same user and the same origin are offered" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "The config editor's session verbs are verb first" | agrees | No editor session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "The allow and deny source lists of a service are checked by the service itself" | agrees | No source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "WireGuard, whose socket the kernel holds" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "is Ze's one named list of addresses and prefixes" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "One keyword, `none`, may stand alone in any address list" | agrees | No address-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "whose own address list is the literal" | agrees | No address-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | No address-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named-definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "An address group names each source of its members by the form of its entries" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "A list may name a defined empty group alongside other members" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "Keep `address-group` with `cidr`" | agrees | No group naming change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "Mixed-family groups with usable members remain valid" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No service source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "Equal-length matches on both service lists deny access" | agrees | No service source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "A management access change that would lock out the committing session" | agrees | No management access change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No startup pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "An address group has at most one membership source" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "An address group `url` accepts HTTP and HTTPS" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "Use the group-level `invert yes` modifier" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No address-group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/plugins/adj_rib_in/yang` | "is narrowed under the Linux `nf_tables` limit" | agrees | No address-group change |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` (`// Design:` page) | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | No encoding change |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | No rebuild change; `showSentRowsForPeer` reads the rebuilt row through `\| advertised` and keeps asserting its resolved next hop |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp/reactor` (`// Design:` page) | "The BGP RIB resolves next hops against directly connected networks" | agrees | No next-hop resolution change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/reactor` (anchored) | "The short form at the edge of the tree is a screen display only" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/reactor` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config printer change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/reactor` | "A validation hint whose line is the line that opens a context" | agrees | No editor change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/reactor` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No config list change |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/reactor` | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | No editor change |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp/reactor` (anchored) | "Follow the RFC, BIRD and FRR for a private-ASN OTC" | agrees | No OTC change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` (`// Design:` page) | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No refresh change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No bridge change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB switch change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "ExaBGP wrapper endpoints request `base64`" | agrees | No event format change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` (anchored) | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | No dampening |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "A peer's link scope is published by the watch fan-out" | agrees | No link-scope change |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/reactor` (`// Design:` page of the LLGR tests) | "use symmetric `short-lived` and `long-lived` containers" | agrees | No GR configuration change; the LLGR tests change only the line they send and where they read `stale-level` (AC-9) |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/reactor` | "Preserve LLGR_STALE on every further advertisement" | agrees | No LLGR_STALE change; the converted LLGR tests keep asserting the stale level of the advertised rows |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/reactor` | "Toward an IBGP neighbour without LLGR" | agrees | No NO_EXPORT change |
| `docs/architecture/le-tooling.md` | Boundaries and invariants | `internal/le/interoplab/bgp`, `internal/le/site/terminaldemo` (primary design document) | "Never import `internal/le` from product code" | agrees | The interop checkers and demo validators only read the converted rows; no product package imports them and they import nothing new |
| `docs/architecture/le-tooling.md` | Design decisions | `internal/le/interoplab/bgp`, `internal/le/site/terminaldemo` | "For Codex CLI, use the in-process adapter and verified reads" | agrees | No hook or Codex adapter change |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` (anchored) | "Each Docker interop suite and scenario checks only the kernel capabilities" | agrees | No interop suite change |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "End the historical 4.2 api-flow comparison" | agrees | No interop scenario change |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "Repair the scoped VPN helper startup race" | agrees | No interop helper change |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/bgp/plugins/rib` (`// Design:` page of `fleet_samples.go`) | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | No managed listener or certificate change; `bgp-rib` gains a hidden query command and calls shared filters, and its fleet samples are untouched |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/bgp/plugins/rib` | "An authorized operator can commit the first or a later version of a declared device’s configuration while it is offline" | agrees | No fleet configuration change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operator line `show rib bgp [| limit ...] | adj-rib-in [...]` or `| pre-policy [...]`, through child 1's partition and child 4's provider RPC.
- `ze doctor` and `show diagnostic <code>` for a `bgp-adj-rib-in` code; a failed replay.
- A selected local route admitted by the reactor.

### Transformation Path
1. **Partition and dispatch** (children 1, 2, 4). `show rib bgp | limit peer edge1 | adj-rib-in` becomes `show rib | limit protocol bgp | limit peer edge1 | adj-rib-in`, authorized on that line, and reaches `request bgp rib provider-query`, which forwards the declared operations to `request bgp adj-rib-in query-routes`.
2. **Adj-RIB-In parsing** (this child). `parseAdjRIBInQueryPipes` and `readPrePolicySelection` read the operations in any order, every shared `| limit` key among them (C-1); a refusal names a problem, a why and a fix in the `show rib bgp` spelling.
3. **Walk** (this child). The store walks its paths under its locks, each BGP key judged by the shared predicates (`aspathmatch`, `attrmatch`) or list filters (`ribinspect`, over the `policy` registry the view loaded); the rows are written without `selected`.
4. **Selection** (this child, Adj-RIB-In view only). With the locks given back, the view asks `bgp-rib` `request bgp rib query-selected` for the rows' path identities in batches and writes each row's `selected`; a failed batch refuses the whole answer (C-3). The pre-policy view writes `null` and asks nothing.
5. **Answer** in child 3's envelope.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `bgp-cmd-rib` -> `bgp-adj-rib-in` | `ForwardToPlugin` to the hidden commands, internal or forked | Yes (`test/plugin/show-rib-bgp-adj-rib-in-fixes.ci`, `test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci`) |
| `bgp-adj-rib-in` -> `bgp-rib` | `DispatchCommandArgs` of the hidden `request bgp rib query-selected`, a JSON batch of path identities and an answer of one boolean each, internal or forked (C-3) | Yes (`TestAdjRIBInSelectedFromBGPRib`, `TestQuerySelectedAnswersSelection`, `show-rib-bgp-adj-rib-in-fixes-forked.ci`) |
| Config -> `bgp-adj-rib-in` | The `policy` root through registry `ConfigReads`, verify and apply in the plugin's config transaction (C-4) | Yes (`TestAdjRIBInReadsPolicyLists`, `show-rib-bgp-adj-rib-in-fixes.ci`, `show-rib-bgp-adj-rib-in-fixes-forked.ci`) |
| Reactor test -> `bgp-rib` | `SendExecuteCommand` of `request bgp rib query-routes` | Yes (`reactor` unit tests: `bound_legacy_wire_test.go`, `relay_recovery_test.go`) |

### Changed-Wire Census

**Search evidence:** `git grep -n 'show bgp rib' -- internal/component/bgp/plugins/adj_rib_in internal/component/bgp/reactor` on 2026-12-15 (positive control: `register_doctor_codes.go` `fixShowAdjRIBIn`); `git grep -n '"sent"\|| sent'` in the same directories for the deleted view; `git grep -n 'moved under | limit'` in `adj_rib_in` for the former-filter recogniser; `git grep -ln 'show bgp rib | adj-rib-in\|show bgp rib | pre-policy'` over the tree for the readers outside these directories.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Fix and problem texts naming `show bgp rib` | writer | `adj_rib_in/rib.go` `OnExecuteCommand`; `rib_commands.go` `parseAdjRIBInQueryPipes`, `readPeerLimit`, `adjRIBInStatusLimits`; `pre_policy_view.go` `readPrePolicySelection`; `register_doctor_codes.go` `fixShowAdjRIBIn` and the remedy prose; `replay_failure_decls.go` `fixShowAdjRIBInStatus`; `reactor/selected_origin.go` `selectOrigin` | The first grep | Converted to `ze show rib bgp ...`, every `\| limit` before the view |
| Fix and problem texts naming `show bgp rib` | reader | The operator who runs the fix; `adj_rib_in` tests asserting the texts (`adj_rib_in_stage3_test.go`, `pre_policy_limit_asn_test.go`, `rib_limit_asn_test.go`) | The first grep | Converted with the writer; the operator's line is proven by AC-3 |
| Command path `show bgp rib` | writer | `internal/component/bgp/plugins/cmd/rib` `cmdRibShow` (child 4) | Child 4's census | Deleted by child 4 in the shared commit |
| Command path `show bgp rib` | reader (tests and comments here) | `adj_rib_in` `answerOf`, `rib_shape_test.go`, `rfc7947_filtered_test.go`, `adj_rib_in_longest_match_test.go`, `nlri_hex_test.go`, `rib_validation_unversioned_test.go`, `rib.go` and `rib_commands.go` comments; `reactor/import_observation.go`, `import_observation_test.go`, `llgr_lifecycle_writer_test.go` `llgrWriterRoutes`, `reactor_readvertise_selected_test.go` `showSentRowsForPeer` | The first grep | Converted to `show rib bgp ...`, every `\| limit` before the view |
| Command path `show bgp rib` | reader (Adj-RIB-In view spellings elsewhere) | `docs/architecture/plugin/rib-storage-design.md` (this child, AC-11); the other pages, the demos, `internal/le/interoplab/bgp`, `internal/le/site/terminaldemo`, `internal/component/bgp/importobserve`, `cmd/rib` (children 4, 13, 14) | The fourth grep | Converted in the shared commit by the named child |
| Plugin command `show bgp rib` of `bgp-rib` | writer | `internal/component/bgp/plugins/rib` `commandDecls` (child 5) | Child 5's census | Replaced by child 5 with `request bgp rib query-routes` in the shared commit |
| Plugin command `show bgp rib` of `bgp-rib` | reader | `reactor/bound_legacy_wire_test.go` `ribCount`, `relay_recovery_test.go` | `Command: "show bgp rib"` | Converted to `request bgp rib query-routes` |
| View `\| sent` of BGP's table | writer | `cmd/rib` `pipeOpSent` (child 4), `bgp-rib` `scopeKeywords` (child 5) | Children 4 and 5 | Deleted by them in the shared commit |
| View `\| sent` of BGP's table | reader | `reactor/llgr_lifecycle_writer_test.go`, `llgr_down_writer_test.go`, `reactor_readvertise_selected_test.go`, `bound_legacy_wire_test.go`, `relay_recovery_test.go` | The `sent` grep | Converted to `\| advertised` |
| BGP row keys `peer`, `direction`, `stale-level` at the top of a row | writer | `bgp-rib` `showRow`, `writeStaleFact` (child 5) | Child 5 C-2 | Moved under `attributes` by child 5 in the shared commit |
| BGP row keys `peer`, `direction`, `stale-level` at the top of a row | reader | `reactor/relay_recovery_test.go` row struct, `llgr_lifecycle_writer_test.go` `llgrWriterRoute` | Struct tags | Read under `attributes` |
| Shared `\| limit` keys reaching the Adj-RIB-In and pre-policy views | writer | The operator's `show rib bgp \| limit <key> <value> \| adj-rib-in` (or `\| pre-policy`) line, each value validated by the key's kind (child 3: `routing-table` for `table`) and forwarded by child 4's `request bgp rib provider-query` | Children 3 and 4 (R8, child 5 C-8) | New keys forwarded as the existing `\| limit` operations are |
| Shared `\| limit` keys reaching the Adj-RIB-In and pre-policy views | reader | `parseAdjRIBInQueryPipes`, `adjRIBInStatusLimits`, `readPrePolicySelection` | `longer`, `next-hop`, `table`, the BGP keys `path`, `regexp`, `community`, `community-list`, `as-path-list`, `origin`, `rpki`, `stale` (and on pre-policy `longest-match`, `covering`, `prefix`) refused today as unsupported keys | Read (C-1, AC-15, AC-16), the BGP keys through the shared predicates and list filters (C-4); only `stale` on both views and `rpki` on pre-policy, which have no fact in the store, keep a refusal, this child's own, whose fix is the line on `\| received` (C-1) |
| Selection question `request bgp rib query-selected` | writer | `bgp-adj-rib-in` row writer of `queryRoutes`, through `ribinspect`'s batching client and `DispatchCommandArgs`; its bus send grant `cli:request bgp rib query-selected` beside `cli:request bgp rib flowspec-gate` in `adjRIBInBusSends` | New (C-3) | New hidden command, no former spelling |
| Selection question `request bgp rib query-selected` | reader | `bgp-rib` `commandDecls` and its command handler; its hidden node under `request bgp rib` in `ze-rib-cmd.yang` with `leaf query` (length `1..16777216`) and the `bgp-cmd-rib` `positionalCommands` entry that serves it, as for `request bgp adj-rib-in eligibility`; all owned by this child | New (C-3) | New; write-authorized, refused to `read-only` as child 5 AC-16 states for `query-routes` |
| Shared filter predicates and list filters | writer | `aspathmatch`, `attrmatch`, `ribinspect` (C-4) | `rib_pipeline.go`, `rib_pipeline_predicate.go`, `rib_pipeline_policy.go` today | Moved out of `bgp-rib`, one implementation each |
| Shared filter predicates and list filters | reader | `bgp-rib` pipeline stages of `path`, `regexp`, `community`, `community-list` and `as-path-list`, owned by this child; `bgp-adj-rib-in` views; `bgp-rib`'s `origin` stage, owned by child 5 (its C-6, AC-11), which compares the ORIGIN word through this child's `attrmatch` ORIGIN predicate (a path carrying no ORIGIN matches no value, child 5 AC-11) | The same | `bgp-rib` call sites of the five filters converted by this child in the shared commit; the `origin` call site written by child 5 (C-4) |
| Configured `policy` root delivered to a plugin that reads it | writer | The config transaction's delivery of every root a plugin's registry `ConfigRoots` and `ConfigReads` name (`plugin/server` `joinConfigReads`, `registryConfigReads`) | `bgp-rib`'s `ConfigReads: {configRootRIB, "policy"}` (`rib/register.go`) | Unchanged: the delivery already serves `ConfigReads`; one more reader joins |
| Configured `policy` root delivered to a plugin that reads it | reader | `bgp-rib` `config_tx.go` `parseRIBConfigSections` (unchanged); `bgp-adj-rib-in` registry `ConfigReads` (`adj_rib_in/register.go`) and its `sdk.NewConfigTx` parse (`rib.go`) | The same | `bgp-adj-rib-in` added as a reader (C-4) |
| Pipe operation `peer`, `family`, `prefix`, `exact` or `covering` reaching the hidden commands | writer | No sender in the tree: the third grep finds only the recognisers; a typed `\| peer` is refused by the command registry as an undeclared operation before dispatch | The third grep | Nothing to convert |
| Pipe operation `peer`, `family`, `prefix`, `exact` or `covering` reaching the hidden commands | reader | `parseAdjRIBInQueryPipes` and `readPrePolicySelection` "moved under \| limit" branches | The third grep | Deleted (C-2): the operation gets the refusal of any operation the command does not take |
| Row of the `query-routes` and `query-pre-policy` answers | writer | `adj_rib_in` row writers of `queryRoutes` and the pre-policy `show`, keyed by the `routeKey*` constants of `rib_commands.go`: store fields at the top, no core keys | `git grep -ln 'adj-rib-in query-routes\|adj-rib-in query-pre-policy\|"attr-hex"\|"validation-state"'` over the tree | Converted to the Adj-RIB-In row contract (AC-12, AC-13); the replay pages, the validation answers and `enable-validation`'s route snapshot keep their keys |
| Row of the `query-routes` and `query-pre-policy` answers | reader (this child) | The `adj_rib_in` and reactor tests of AC-14 | The same grep | Converted (AC-14) |
| Row of the `query-routes` and `query-pre-policy` answers | reader (other directories) | `internal/component/bgp/plugins/cmd/rib` `rib_stage3_test.go`, `adj_rib_in_nodes_test.go`; `internal/le/interoplab/bgp` `check_rfc7947_filtered.go`, `check_rpki_reload.go`, `helper.go`; `internal/le/site/terminaldemo` `validate_rpki.go`, `validate_policy_evidence.go`; the demo transcripts and tapes under `demos/terminal` (`irr-filter`, `rpki`, `showcase`, `topics/irr`, `topics/rpki`) | The same grep | Converted by this child in the shared commit (the set rule: a child converts every user of what it changes), to the core keys at the top and the store's fields under `attributes` (AC-14) |
| Row of the `query-routes` and `query-pre-policy` answers | reader (forwarder) | `internal/component/bgp/plugins/cmd/rib` `forwardRibRoutes` (child 4) | Passes the answer through | Unchanged: it reads no row key |

### Integration Points
- Child 4's `request bgp rib provider-query`: forwards to the unchanged hidden command names.
- Child 1's `show rib` partition: `answerOf` and `TestAdjRIBInFixesParse` read it.
- Child 3's `routing-table` kind: validates `| limit table` before dispatch.
- Child 3's E-1 and E-2 exception for a view whose rows precede the protocol's own selection: the pre-policy rows' `null` keys (C-3).
- Child 5's selection record (C-7): `request bgp rib query-selected` answers from it; child 5's `origin` filter calls `attrmatch` (C-4).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Lines reach `bgp-adj-rib-in` through the partition and the provider RPC |
| No unintended coupling (components stay isolated) | Yes | Neither plugin imports the other: both import the core leaves `aspathmatch` and `attrmatch` and the component package `ribinspect`, which imports the policy component, `policychain` and `policyview` (as `bgp-rib` does today) and no plugin; the selection question crosses by command dispatch, so it works forked; `internal/core/bgp` imports no component |
| No duplicated functionality (extends existing, does not recreate) | Yes | The parsers are extended; the six BGP filters `bgp-rib` runs today are moved to one shared implementation each and called by both plugins, not copied (C-4, AC-18); the selection is asked of `bgp-rib`, not recomputed (C-3); the RPKI answer stays child 5's |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Control-plane texts |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | No registration changes |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | No list learns a new name; the table names come from the `routing-table` kind |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Children 4, 5, 6, 11, 12, 13 and 14 land in one implementation commit | Main session split of 2026-12-15 and its review (R2) | A commit between them leaves a fix naming a deleted path or a test calling a command that no longer exists | Landed together in commit `e78b5dc8b7` (`bgp, bmp, rib: move BGP, BMP, and Adj-RIB-In onto show rib`) plus `8ddfc7d5e3` (`docs/architecture/api/commands.md` row amendment) | confirmed |
| A-2 | The reactor test binary that dispatches operator lines links `show rib`'s owner and the `bgp` provider, as it links `show bgp rib` today | Some reactor test files import `internal/component/plugin/all` | `show rib bgp` is unknown in the test | `internal/component/bgp/reactor/fixture_operator_dispatch_test.go`, `llgr_lifecycle_writer_test.go`, and `reactor_readvertise_selected_test.go` dispatch `show rib bgp` and pass in the `reactor` unit suite | confirmed |
| A-3 | `bgp-adj-rib-in` reads its declared operations in any order | `parseAdjRIBInQueryPipes` and `readPrePolicySelection` loop over every operation and key on its name | A fix with `\| limit` first is refused | `TestAdjRIBInFixesParse` (`internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go`) and `show-rib-bgp-adj-rib-in-fixes.ci` | confirmed |
| A-4 | Child 4's partition hands every shared `\| limit` to `bgp-adj-rib-in` like the keys it forwards today | Child 4 AC-2, R8 | A shared key never reaches the view | `TestAdjRIBInLimitTable`, `TestAdjRIBInSharedKeys`, and `show-rib-bgp-adj-rib-in-fixes.ci` | confirmed |
| A-5 | `bgp-adj-rib-in` reaches `request bgp rib query-selected` with a `cli:` send grant, as it reaches `request bgp rib flowspec-gate`; the command's declaration (hidden node with `leaf query` under `request bgp rib` in `ze-rib-cmd.yang`, served by `bgp-cmd-rib`'s `positionalCommands`, write-authorized) is decided in C-3, not assumed | `adj_rib_in/register.go` `adjRIBInBusSends`; C-3 | The selection question is refused at dispatch | `adjRIBInBusSends` (`adj_rib_in/register.go`), `query-selected` container (`cmd/rib/yang/ze-rib-cmd.yang`), `positionalCommands` (`cmd/rib/rib.go`), `TestAdjRIBInSelectedFromBGPRib`, and `show-rib-bgp-adj-rib-in-fixes-forked.ci` | confirmed |
| A-6 | `bgp-rib` holds one path per (peer address, family, NLRI with path-id) identity the Adj-RIB-In store also keys by, so the question names a path it can find | `bgp-rib` per-peer `storage` (`PeerRIB`, `FamilyRIB`); `adj_rib_in` `compactRouteKey` | A path `bgp-rib` holds is answered `false` as unknown | `TestQuerySelectedAnswersSelection` (`internal/component/bgp/plugins/rib/show_rib_query_selected_test.go`) over CIDR winner/multipath/loser, ADD-PATH path-ids, relabeled VPN, and FlowSpec | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A converted fix keeps `\| limit` after the view | `TestAdjRIBInFixesParse` | Every fix is parsed through the `show rib` declaration |
| R-2 | A reactor test passes vacuously after conversion (an empty answer read as no route) | Its assertions | Each converted test keeps its positive assertion on a route that is present |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The fixes `bgp-adj-rib-in` and the reactor name, and the reactor's RIB tests |
| How is it reverted? | Standard revert of the commit shared with children 4, 5, 6, 12, 13, 14 |
| Who else touches this path? | Child 4 (forward), child 5 (`request bgp rib query-routes`, row, `origin` filter calling `attrmatch`, RPKI answer in `adj_rib_in`) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib bgp \| adj-rib-in \| first 0`, then its fix | -> | `parseAdjRIBInQueryPipes` refusal and the fixed line | `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` |
| `show rib bgp \| limit table default \| adj-rib-in` | -> | `\| limit table` in the Adj-RIB-In parser | `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Each refusal of `bgp-adj-rib-in`'s hidden commands: positional arguments on `\| pre-policy`, a `\| limit` with no value, an unsupported key, an unknown family, an invalid prefix or address, a repeated key, a second peer selection, an `asn` value that is not an AS number, `\| first`, `\| last` or `\| match` without a valid argument, a route operation on `\| status`, on `\| adj-rib-in`, `\| pre-policy` and `\| adj-rib-in \| status` | Each answers a problem, a why and a fix; the problem and the why are those of today but for the command they name, and a pre-policy refusal that had none gains them; the fix names `ze show rib bgp` with every `\| limit` before the view (`ze show rib bgp \| limit peer <peer> \| limit family <afi/safi> \| pre-policy`, `ze show rib bgp \| limit asn 65001 \| adj-rib-in`, `ze show rib bgp \| limit family ipv4/unicast \| adj-rib-in`, `ze show rib bgp \| adj-rib-in \| first 10`); a problem naming the view names `show rib bgp \| pre-policy` | None |
| AC-2 | `ze doctor` and `show diagnostic <code>` for each `bgp-adj-rib-in` code naming an inspection command; a replay failure | The fix is `ze show rib bgp \| adj-rib-in` or `ze show rib bgp \| adj-rib-in \| status`, and the remedy prose names `ze show rib bgp \| adj-rib-in` | None |
| AC-3 | Every fix of AC-1 and AC-2, placeholders filled with a valid value | Parsed through the `show rib` declaration (children 1, 3, 4) it is admitted, and its declared operations reach the `bgp-adj-rib-in` command the view names (umbrella I-6) | None |
| AC-4 | The `adj_rib_in` tests that drive a chain (`answerOf`) | Drive `show rib bgp \| adj-rib-in ...` and `show rib bgp \| ... \| pre-policy ...` through the `show rib` declaration and assert the answers they asserted before | None |
| AC-5 | `show rib bgp \| limit table default \| adj-rib-in`, the same with `\| pre-policy` and with `\| adj-rib-in \| status`; `\| limit table <another configured table>`; an unknown table | `default` answers every row and count the line without it answers; another configured table answers the empty route list and zero counts, BGP's table being `default` (child 3 E-3); an unknown table is refused by the `routing-table` kind before dispatch (R8, C-1) | None |
| AC-15 | `show rib bgp \| limit longer 10.0.0.0/8 \| adj-rib-in`, `\| limit next-hop 192.0.2.1 \| adj-rib-in`, and on `\| pre-policy` each of `longest-match`, `covering`, `longer`, `prefix`, `next-hop`, over a store holding prefixes inside and outside `10.0.0.0/8` and paths with two next hops | `longer` answers the rows of every prefix inside `10.0.0.0/8`; `next-hop` the rows whose stored next hop is the address; on `\| pre-policy`, `longest-match`, `covering`, `prefix` answer as on `\| adj-rib-in`; a value the key's kind refuses is refused before dispatch; no shared key is refused by either view (C-1, child 5 C-8) | None |
| AC-16 | On `\| adj-rib-in` and `\| pre-policy`, over stored paths that differ in AS_PATH, COMMUNITIES, ORIGIN and (Adj-RIB-In) validation state: `\| limit path <as-path>`, `regexp <re>`, `as-path-list <list>`, `asn <n>`, `community <c>`, `community-list <list>`, `origin igp`, `rpki invalid` (Adj-RIB-In); `\| limit stale gr` on both views; `\| limit rpki valid` on `\| pre-policy` | Each key answers the rows whose stored attribute (or, for `rpki`, stored validation state) matches, read from the stored `attr-hex` or pre-policy attributes, and no other row; `path`, `regexp`, `community` and `origin` judge through the core leaves `aspathmatch` and `attrmatch`, and `community-list` and `as-path-list` through `ribinspect` over the configured lists the view loaded, an unknown list name refused with the names held, as on `\| received` (C-4); `stale` on both views and `rpki` on `\| pre-policy` are refused with this child's refusal: a problem naming the key and the view, a why naming the fact the store lacks and the view that holds it, and the one fix `ze show rib bgp \| limit stale gr \| received` (`\| limit rpki valid \| received` for the `rpki` line, the value as typed, the line's other `\| limit` operations kept before the view) (C-1) | None |
| AC-17 | `show rib bgp \| adj-rib-in \| json` over a store holding a path `bgp-rib` selected as best, a multipath sibling, a path `bgp-rib` holds unselected, and a path `bgp-rib` holds no path for; then the same line with `bgp-rib` stopped, and with `request bgp rib query-selected` not answering within `ribevents.GateLookupTimeout` | The first two rows `selected` `true`, the other two `false`, from one batch question per `ribinspect.SelectionBatchMax` rows asked after the walk; with `bgp-rib` stopped or silent the whole line is refused with a problem, a why naming `bgp-rib` and the cause, and the fix for that cause (`ze doctor`; the line itself for a timeout), and no row is written with `selected` `false`; `\| count` and `\| status` answer without asking; forked `bgp-adj-rib-in` answers the same (C-3) | None |
| AC-18 | The `path`, `regexp`, `community` and `origin` predicates and the `community-list` and `as-path-list` filters | One implementation each: the predicates in `internal/core/bgp/aspathmatch` and `internal/core/bgp/attrmatch`, the list filters in `internal/component/bgp/ribinspect`; `bgp-rib`'s filters call them and keep their answers on `\| received` and `\| candidates` (its existing tests unchanged and green); `poolContainsCommunity`, `asPathRegexpMatch` and the inspection-policy compile no longer exist in `internal/component/bgp/plugins/rib`; no package under `internal/core/bgp` imports `internal/component` (C-4) | None |
| AC-19 | A config whose `policy` holds a community list `cl1` and an AS-path list `al1`, with `show rib bgp \| limit community-list cl1 \| adj-rib-in` and `\| limit as-path-list al1 \| pre-policy`; then a reload that adds `cl2` and one that removes `cl1`; `bgp-adj-rib-in` forked and internal | The lines answer the rows the lists match; after the first reload `cl2` answers on both views; after the second, `cl1` is refused naming the lists held; `bgp-adj-rib-in` receives `policy` through its registry `ConfigReads` and a `policy`-only config does not load it (C-4) | None |
| AC-6 | A pipe operation `peer`, `family`, `prefix`, `exact` or `covering` reaching the hidden commands | Refused with the generic refusal any undeclared operation gets, the same why and fix the command registry's `undeclaredOperationRefusal` gives for `show rib` ("show rib declares no pipe operation named <op>, and no generic pipe operation has that name", fix `show command help "show rib"`); the fix names no `\| limit` key, and no text says the filter "moved" (Ruling 2, C-2) | None |
| AC-7 | `bgp-adj-rib-in` forked | The refusals of AC-1 and the answers of AC-5 equal the internal ones | None |
| AC-8 | The reactor refusal of a selected local route whose native NLRI differs from its admission | Its problem and why are unchanged and its fix is `ze show rib bgp` | None |
| AC-9 | The reactor tests that read BGP's table: `llgrWriterRoutes`, `showSentRowsForPeer`, `ribCount`, the recovery survivor query | Operator lines are `show rib bgp \| limit peer <p> \| received` or `\| advertised`; plugin-direct calls send `request bgp rib query-routes` with `\| limit peer <p>` and `\| advertised`; `peer`, `direction` and `stale-level` are read under `attributes` (child 5 C-2); each test keeps its positive assertions on the routes present | None |
| AC-10 | Every line of `internal/component/bgp/plugins/adj_rib_in` and `internal/component/bgp/reactor` that named `show bgp rib`, and every use of the `\| sent` BGP view there | Each names `show rib bgp ...`, `\| advertised` or `request bgp rib query-routes` in its place; `git grep 'show bgp rib'` over the two directories then returns no line | None: neither directory holds a history record |
| AC-11 | `docs/architecture/plugin/rib-storage-design.md`, the sections "Opt-in original received routes", "Validation eligibility", "Declared grammar of the RIB and Adj-RIB-In requests" and "The longest-match read" | Each names `show rib bgp ... \| pre-policy` or `\| adj-rib-in` with every `\| limit` before the view, the `\| limit table` key of C-1, the row contract of AC-12 and AC-13, and the hidden query commands reached through the `bgp` provider's `request bgp rib provider-query`; "Declared grammar of the RIB and Adj-RIB-In requests" also lists `query-selected` among the `request bgp rib` commands whose handler reads words, its JSON batch a `query` leaf declaring the 16 MiB length, served by `positionalCommands`, and sent by `bgp-adj-rib-in` with pre-split words | None |
| AC-12 | `show rib bgp \| adj-rib-in \| json` over a store holding an eligible path, a path a validation decision holds ineligible, a path RFC 7947 retention holds import-filtered, an ADD-PATH prefix with two paths, and a VPN route | The `routes` envelope of child 3 with one flat row per stored path, each row carrying the fourteen core keys of the Adj-RIB-In row contract (Design presentation): `protocol` `bgp`, `family` canonical, `table` `default`, `selected` the answer `bgp-rib` gave for that path (C-3, AC-17), `hidden` true with `hidden-reason` `validation-ineligible` on the ineligible path and `import-policy-denied` on the filtered one, `hidden` false with `hidden-reason` `null` on the eligible paths, `next-hop` and `metric` the values the store holds, `age`, `distance`, `ecmp-paths`, `interface`, `route-type` `null`; the store's own fields (`peer`, `address`, `peer-name`, `peer-owner`, `path-id`, `connection-id`, `key`, `seq-index`, `attr-hex`, `nhop-hex`, `nlri-hex`, `validation-state`, `ineligible`, `filtered`, `filter-step`) under `attributes` with the path attributes; the envelope carries E-5's `routes-total`, `prefixes-total` and `routes-selected` | None |
| AC-13 | `show rib bgp \| limit peer <p> \| pre-policy \| json` over a watched peer and family, holding a path import policy later accepts and one it later denies | The same envelope and fourteen core keys, `selected`, `hidden` and `hidden-reason` JSON `null` on every row, both paths alike, under child 3's E-1 and E-2 exception for a view whose rows precede the protocol's own selection (C-3); no row writes `false`; `coverage` and `selection-totals` stay objects of the view's envelope beside `routes`, `selection-totals` carrying only the counts E-5's `routes-total` and `prefixes-total` do not; `\| count`, `\| status` and `\| summary` keep their own answers | None |
| AC-14 | Every reader of the Adj-RIB-In row keys: `adj_rib_in` tests (`rib_shape_test.go`, `rfc7947_filtered_test.go`, `adj_rib_in_longest_match_test.go`, `rib_validation_unversioned_test.go`, `rfc7606_rib_test.go`); `reactor/rfc7947_filtered_received_test.go`, `rfc7947_filtered_conformance_test.go`, `rfc7947_filtered_partial_test.go`, `rfc7947_filtered_selection_test.go`; `cmd/rib` `rib_stage3_test.go`, `adj_rib_in_nodes_test.go`; `internal/le/interoplab/bgp` `check_rfc7947_filtered.go`, `check_rpki_reload.go`, `helper.go`; `internal/le/site/terminaldemo` `validate_rpki.go`, `validate_policy_evidence.go`; the `demos/terminal` transcripts and tapes showing these views | Each reads the core keys at the top of the row and the store's fields under `attributes`, and a line typed into the CLI (the `ze cli` argv of the interop checkers, the demos) shows `show rib bgp ... \| adj-rib-in` or `\| pre-policy` with every `\| limit` before the view; a line a plugin or an in-process harness dispatches takes the canonical spelling of child 13 D-1 instead, because the plugin's grant `cli:show rib \| limit protocol <p>` (child 13 D-4) matches only that form at the bus send gate and the dispatcher's check: the RPKI observer plugin of `helper.go` dispatches `show rib \| limit protocol bgp \| adj-rib-in` under the grant `cli:show rib \| limit protocol bgp`, never `show rib bgp ... \| adj-rib-in`; each test and checker keeps its positive assertions, and the converted interop checkers pass when their scenarios rerun | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Mistypes `show rib bgp \| adj-rib-in \| first 0`, then runs the fix | Refusal naming `ze show rib bgp \| adj-rib-in \| first 10`, which answers | `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` |
| 2 | Follows a `bgp-adj-rib-in` doctor fix | `ze show rib bgp \| adj-rib-in` answers the stored routes | `TestAdjRIBInFixesParse` and the `.ci` above |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestAdjRIBInFixesNameShowRib` | AC-1, AC-2: every refusal has a problem, a why and a fix; every fix and problem text names `show rib bgp`, `\| limit` before the view | |
| `TestAdjRIBInFixesParse` | AC-3: each fix, placeholders filled, admitted by the `show rib` declaration with its operations reaching the named view | |
| `TestAdjRIBInLimitTable` | AC-5 | |
| `TestAdjRIBInSharedKeys` | AC-15: every shared key on both views, none refused | |
| `TestAdjRIBInBGPKeys` | AC-16: each BGP key over stored paths that differ in it, on both views; `stale`, and `rpki` on pre-policy, refused with the fix naming the `\| received` line | |
| `TestAdjRIBInFormerFilterOperationRefused` | AC-6 | |
| `TestSelectedOriginNativeMismatchFix` | AC-8 | |
| `TestAdjRIBInRowsCarryCoreKeys` | AC-12: the five stored paths, each row's fourteen core keys and values, the store's fields under `attributes` | |
| `TestPrePolicyRowsCarryCoreKeys` | AC-13: `selected`, `hidden`, `hidden-reason` and the envelope's `routes-selected` JSON `null` on a path import policy later accepts and one it later denies | |
| `TestAdjRIBInSelectedFromBGPRib` | AC-17: the winner and a multipath sibling `true`, an unselected and an unknown path `false`, one question per batch after the walk; forked alike | |
| `TestAdjRIBInSelectionUnavailableRefused` | AC-17: `bgp-rib` stopped, a timeout, a wrong status and a short answer each refuse the whole line with problem, why and the cause's fix, and no row is written | |
| `TestAdjRIBInStaleAndPrePolicyRPKIRefusal` | AC-16: the refusal's problem names the key and view, its why the missing fact, its fix the `\| received` line, which `TestAdjRIBInFixesParse` also admits | |
| `TestQuerySelectedAnswersSelection` (`internal/component/bgp/plugins/rib`) | AC-17: `request bgp rib query-selected` answers `true` for the winner and each multipath sibling, `false` otherwise, in question order | |
| `TestASPathRegexpMatch` (`internal/core/bgp/aspathmatch`), `TestCommunityMembership`, `TestOriginMatch` (`internal/core/bgp/attrmatch`) | AC-18: the moved predicates over empty, one-element and many-element values, AS4 numbers, and each ORIGIN word, with a path carrying no ORIGIN matching no value (child 5 AC-11) | |
| `TestInspectionListFilter` (`internal/component/bgp/ribinspect`) | AC-18, AC-19: a configured community list and AS-path list match, an unknown name refused listing the names held | |
| `TestAdjRIBInReadsPolicyLists` | AC-19: the `policy` root reaches the views at apply, a reload adds and removes a list | |
| `bgp-rib` pipeline tests of `path`, `regexp`, `community`, `community-list`, `as-path-list` (unchanged) | AC-18: the same answers through the shared implementations | |
| Converted `adj_rib_in` and reactor tests | AC-4, AC-9, AC-14 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `\| first` / `\| last` count (unchanged) | 1 and up | 1 | 0 | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `show-rib-bgp-adj-rib-in-fixes` | `test/plugin/` | AC-1, AC-3, AC-5, AC-12, story 1 | |
| `show-rib-bgp-adj-rib-in-fixes-forked` | `test/plugin/` | AC-7 | |

### Interop Tests (Scope: protocol)
No wire-visible protocol behavior changes, so no new scenario. The interop checkers this child converts (`check_rfc7947_filtered.go`, `check_rpki_reload.go`, `helper.go` in `internal/le/interoplab/bgp`) are rerun in their existing scenarios to prove they read the converted rows (AC-14).

## Subsystems changed
- `internal/component/bgp/plugins/adj_rib_in` - refusal, doctor and replay fixes and problem texts on `show rib bgp`; the why and fix of every pre-policy refusal; every shared `| limit` key on the Adj-RIB-In and pre-policy views; deletion of the "moved under | limit" branches; the Adj-RIB-In row contract of the two views; tests and comments
- `internal/component/bgp/reactor` - the selected-origin refusal fix; comments; the tests reading BGP's table and the Adj-RIB-In rows
- `internal/component/bgp/plugins/cmd/rib` - the tests reading the Adj-RIB-In rows, converted to the row contract; the hidden `request bgp rib query-selected` node in `ze-rib-cmd.yang` (`leaf query`, length `1..16777216`) and its `positionalCommands` entry (C-3)
- `internal/le/interoplab/bgp` - the interop checkers reading the Adj-RIB-In rows, converted to the row contract
- `internal/le/site/terminaldemo` - the demo validators reading the Adj-RIB-In rows, converted to the row contract
- `internal/component/bgp/plugins/rib` - the hidden command `request bgp rib query-selected` answering BGP's selection for a batch of path identities (C-3); the `path`, `regexp` and `community` filters calling the core leaves and the `community-list` and `as-path-list` filters calling `ribinspect`, their own copies deleted (C-4)
- `internal/component/bgp/ribinspect` - new: the configured-list inspection filters both RIB plugins call, and the selection question's types and batching client (C-3, C-4)
- `internal/core/bgp/aspathmatch` - the regexp match over an AS path (C-4)
- `internal/core/bgp/attrmatch` - new: the COMMUNITIES membership test and the ORIGIN match (C-4)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `request bgp rib query-selected`, owned by this child, is a hidden (`ze:hidden`) node under `request bgp rib` in `ze-rib-cmd.yang`, beside `flowspec-gate`, with its JSON batch word declared as `leaf query`, type string, length `1..16777216`, and served by `bgp-cmd-rib`'s builtin proxy through a `positionalCommands` entry, as `request bgp adj-rib-in eligibility` is (rib-storage-design, "Declared grammar of the RIB and Adj-RIB-In requests"; C-3); not a node of `ze-rib-api.yang`; the Adj-RIB-In hidden command nodes are child 4's |
| YANG validation constraints | N-A | No config leaf |
| YANG custom validators | N-A | No config leaf |
| CLI commands/flags | N-A | Child 4 |
| CLI grammar (keyword before value) | N-A | No grammar change |
| Editor autocomplete | N-A | Child 1 |
| Functional test for new RPC/API | Yes | Functional Tests |
| Pipe completeness | Yes | Every shared `\| limit` key on the Adj-RIB-In and pre-policy views |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | None |
| Doctor code per problem class | N-A | No new class; fixes converted |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | None |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | Child 4 converts the pages naming the command |
| 4 | API/RPC added/changed? | Yes | The hidden plugin-to-plugin command and RPC `request bgp rib query-selected` of `bgp-rib` (C-3): `docs/architecture/plugin/rib-storage-design.md`, "Declared grammar of the RIB and Adj-RIB-In requests" (the command in its list, its 16 MiB `query` leaf, its `positionalCommands` entry and its sender, AC-11), and the section that describes the selection question beside the eligibility and FlowSpec questions (its JSON batch, its answer of one boolean per question, `ribinspect.SelectionBatchMax` and `ribevents.GateLookupTimeout`, every failure refusing the whole answer) |
| 5 | Plugin added/changed? | Yes | `bgp-rib` gains the hidden command `request bgp rib query-selected`; `bgp-adj-rib-in` gains a `ConfigReads` entry for `policy` and the send grant `cli:request bgp rib query-selected` (C-3, C-4): `docs/guide/plugins.md`, the `bgp-adj-rib-in` row of the plugin table (it reads `policy` and asks `bgp-rib` for the selection), and `docs/architecture/plugin/rib-storage-design.md` as in row 4 and row 12 |
| 6 | Has a user guide page? | No | None |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/plugin/rib-storage-design.md`, the four sections of AC-11, edited by this child, and its text on the `bgp-rib` inspection filters, which now live in `ribinspect` and the core leaves, with the selection question `request bgp rib query-selected`; `internal/core/bgp/README.md` and `docs/architecture/wire/README.md` gain `attrmatch` and the regexp match of `aspathmatch`; `internal/component/bgp/README.md` gains `ribinspect`; child 4's scripted rename then finds nothing left in them |
| 13 | Route metadata keys added/changed? | No | Child 5 |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Registered command `request bgp rib query-selected` in `bgp-rib`'s `commandDecls` and `bgp-cmd-rib`'s `positionalCommands`; `bgp-adj-rib-in`'s registration gains the send `cli:request bgp rib query-selected` in `adjRIBInBusSends` and `policy` in `ConfigReads`: `docs/architecture/plugin/rib-storage-design.md` (row 4) and `docs/guide/plugins.md` (row 5) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors spec plan/release/features/spec-show-rib-11-bgp-received.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | AC-11; the rest by child 4's scripted rename |

## Design presentation

### What changes
- **Fixes:** every `bgp-adj-rib-in` and reactor fix names `ze show rib bgp ...`, every `| limit` before the view, and parses; every pre-policy refusal names a problem, a why and a fix.
- **Shared keys:** every shared `| limit` key of `show rib`, `table`, `longer` and `next-hop` included, answered by both views (C-1).
- **Rows:** the two views' rows follow the row rules of `show rib`, and every reader of them is converted (C-3, AC-12 to AC-14); `selected` on an Adj-RIB-In row is `bgp-rib`'s answer, asked in one batch after the walk, and pre-policy rows carry `null` for `selected`, `hidden` and `hidden-reason` (C-3, AC-17).
- **One filter, one implementation:** the BGP filters `bgp-rib` runs move to core leaves and one component package that both plugins call; `bgp-adj-rib-in` reads the configured `policy` lists as `bgp-rib` does (C-4, AC-18, AC-19).
- **Refusals of `stale` and pre-policy `rpki`:** a why naming the missing fact and a fix naming the `| received` line (C-1).
- **Former filter operations:** no longer recognised (C-2).
- **Reactor tests:** `show rib bgp`, `| advertised`, `request bgp rib query-routes`, the child 5 row.

### Before and after

| Operator intent | Before | After |
|-----------------|--------|-------|
| Inspect stored received routes from a doctor fix | `ze show bgp rib \| adj-rib-in` | `ze show rib bgp \| adj-rib-in` |
| Pre-policy routes of one peer and family | `ze show bgp rib \| pre-policy \| limit peer <peer> \| limit family <afi/safi>` | `ze show rib bgp \| limit peer <peer> \| limit family <afi/safi> \| pre-policy` |

### Adj-RIB-In row contract (producer: this child; rules: child 3 E-1..E-5, R3)

| Core key | `\| adj-rib-in` row | `\| pre-policy` row |
|----------|---------------------|---------------------|
| `prefix`, `family` | The stored route's prefix as the row shows it today; the canonical family (E-4) | The same |
| `protocol` | `bgp` | `bgp` |
| `selected` | `bgp-rib`'s answer for the path, asked in one batch after the walk: `true` for the winner and each multipath sibling (child 3 E-2, child 5 C-7), else `false`; the whole answer refused when `bgp-rib` cannot answer (C-3) | JSON `null`: the rows precede BGP's selection (child 3 E-1 and E-2 exception; C-3) |
| `hidden`, `hidden-reason` | `true` with `validation-ineligible` on a path the receive gate holds ineligible (a retained `Ineligible` path), `true` with `import-policy-denied` on a path RFC 7947 retention holds (`filtered`), the reasons child 5 C-4 names; `false` and `null` otherwise | JSON `null` and `null`: import policy has not judged the rows, and no exact fact derives it (C-3) |
| `next-hop`, `metric` | The stored next hop and the MED the stored attributes carry, else `null` (E-1) | The same |
| `age` | `null`: the store records no change time | `null` |
| `ecmp-paths`, `interface`, `route-type`, `distance` | `null` | `null` |
| `table` | `default` (E-3) | `default` |
| `attributes` | The path attributes `decodeRawRouteAttributes` decodes, with the store's own fields beside them (`peer`, `address`, `peer-name`, `peer-owner`, `path-id`, `connection-id`, `key`, `seq-index`, `attr-hex`, `nhop-hex`, `nlri-hex`, `validation-state`, `ineligible`, `filtered`, `filter-step`), as child 5 C-2 places BGP's route facts | The path attributes and the pre-policy store's own fields |

One flat row per stored path, ADD-PATH paths and VPN routes included. The envelope is child 3's, with E-5's counters `routes-total`, `prefixes-total` and `routes-selected`; on the pre-policy view, whose rows carry `selected` `null`, `routes-selected` is `null` too, no selection having judged the rows, as child 3's E-5 states for a view under the E-1 exception (`plan/release/features/spec-show-rib-3-sysrib.md`). The pre-policy envelope keeps `coverage` and `selection-totals`, which are objects, as members of the view's envelope beside `routes`; `selection-totals` keeps only the counts E-5 does not carry.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Leave the fix texts to child 14's scripted rename | A rename keeps `\| limit` after the view; the fixes need reordering and a parse proof |
| Refuse `\| limit table`, `longer` or `next-hop` on the Adj-RIB-In views, naming `\| received` | R8 makes `table` a shared key of every provider, and a provider answers every shared word (child 5 C-8); a refusal would make the view's keys depend on which store answers it |
| Keep the Adj-RIB-In rows as they are on `show rib bgp` | Every row `show rib` answers carries the core keys (child 3 E-1), so `\| where`, `\| select` and the renderers read one row shape on every view |
| `selected` `false` on every Adj-RIB-In row, `hidden` `false` on every pre-policy row | A silently wrong value on the path BGP chose and on the path import policy denied (C-3 (b)) |
| Derive pre-policy `hidden` from the path's absence in the Adj-RIB-In store | The two stores key a path differently and a path is absent for reasons other than import policy (C-3 (c)) |
| A second copy of the `path`, `regexp`, `community`, `origin`, `community-list` and `as-path-list` filters in `bgp-adj-rib-in` | Duplicated functionality; one shared implementation instead (C-4) |

### Documents departed from

| Page, section | Departure |
|---------------|-----------|
| `docs/architecture/plugin/rib-storage-design.md`, "Declared grammar of the RIB and Adj-RIB-In requests" | The hidden query commands are reached from the `bgp` provider's `request bgp rib provider-query`, not from `show bgp rib`; the sentence is edited in this work (AC-11) |

| `docs/architecture/api/commands.md`, Design decisions, 2026-11-24 ("Uniform route payload shape and pipe lookup") | Before: an Adj-RIB-In or pre-policy row carries `address`, `peer`, `family`, `prefix`, `key`, `seq-index`, `attr-hex`, `nhop-hex`, `nlri-hex`, `validation-state`, `ineligible`, `filtered` at the top and the path attributes under `attributes`. After: the fourteen core keys at the top, and the store's own fields under `attributes` beside the path attributes. The nesting and the nested lookup stay; the separation of route metadata from path attributes goes, as child 5 C-2 decides (Option A, Thomas 2026-12-15, typed: "put BGP's own route facts under attributes with the path attributes, and update the 2026-11-24 row in docs/architecture/api/commands.md to match"); child 5's implementation edits the row |

### Choices for Thomas

None open. Decided by the main session on 2026-12-15:

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Which `\| limit` keys of `show rib bgp` the Adj-RIB-In and pre-policy views answer; today the Adj-RIB-In view takes `peer`, `asn`, `family`, `prefix`, `exact`, `covering`, `longest-match` and the pre-policy view `peer`, `asn`, `family`, `exact`, each refusing any other key | Every key the line declares, each answered from a fact the store holds | Both views answer every shared `\| limit` key, `table` (R8), `longer` and `next-hop` included, as child 5's C-8 decides for the injected protocol rows: `table default` keeps every row, another configured table answers no row, an unknown table is refused by the `routing-table` kind (AC-5, AC-15). Both views also answer BGP's keys from the facts the store holds (AC-16), because `docs/architecture/api/commands.md` 2026-08-21 "The pipe wins" forbids refusing a pipe the command declares: `path`, `regexp`, `as-path-list` and `asn` read the AS_PATH of the stored attributes (`attr-hex` on an Adj-RIB-In row, `attributes` of the pre-policy store's path), `community` and `community-list` its COMMUNITIES, `origin` its ORIGIN, `peer` the session as today; `rpki` reads the stored RFC 6811 state on the Adj-RIB-In view (`RawRoute.ValidationState`, the fact child 5 C-6 also reads). Two keys have no fact here: `stale`, because neither store holds a graceful-restart stale level (`RawRoute` has no stale level, its `retainedForValidation` bit is "Original GR lifetime, never acceptance", and `bgp-rib` keeps `StaleLevel`), and `rpki` on the pre-policy view, whose store holds identity, NLRI, next hop and attributes and no validation state (`pre_policy_store.go`). Each gets this child's own refusal: the problem names the key and the view (`\| limit stale` cannot narrow `show rib bgp \| adj-rib-in`, or `\| pre-policy`; `\| limit rpki` cannot narrow `show rib bgp \| pre-policy`), the why names the missing fact (the store holds no graceful-restart stale level, which `bgp-rib` keeps for the received paths; the pre-policy store holds no RFC 6811 validation state, which the receive store records after import), and the one fix is the living line on the view that holds the fact, the operator's `\| limit` operations kept before it and the value as typed: `ze show rib bgp \| limit stale gr \| received`, `ze show rib bgp \| limit rpki invalid \| received`. The generic undeclared-operation refusal does not fit: its why ("show rib declares no pipe operation named ...") is false for a key `show rib bgp` declares, and its fix is not the line that answers. The 2026-08-21 "The pipe wins" verdict names both refusals and why its forbids clause does not reach them (Design documents) |
| C-2 | The "filter ... moved under \| limit" refusal of a pipe operation named `peer`, `family`, `prefix`, `exact` or `covering` | (a) delete it; the operation gets the refusal of any operation the command does not take. (b) keep it | (a): it recognises a former spelling, which the 2026-12-13 row of `docs/architecture/api/commands.md` forbids (Ruling 2); found in this child's directory, so fixed here. The refusal is the registry's generic one, whose fix names no operation and so never a near miss (`undeclaredOperationRefusal`, `internal/component/command/pipe_partition.go`); `TestAdjRIBInFormerFilterOperationRefused` compares the two texts |
| C-3 | `selected`, `hidden` and `hidden-reason` on the two views' rows | (a) Adj-RIB-In rows: `selected` from `bgp-rib` in one batch after the walk, `hidden` from the store's own exclusion marks; pre-policy rows: the three keys JSON `null` under child 3's E-1 and E-2 exception. (b) `selected` `false` and `hidden` `false` from the store's own facts on both views. (c) pre-policy `hidden` derived from the path's absence in the Adj-RIB-In store | (a), decided by the main session on 2026-12-15 after the second design judge. **Adj-RIB-In `selected`.** Child 3 E-2 makes `selected` on a provider row true when that protocol chose the path, and BGP's choice is the winner and every multipath sibling (child 5 C-7); the store elects nothing, so it asks the plugin that does. After the walk has given back its locks, the view sends `bgp-rib` one batch question naming each answered row's path identity (peer address, family, NLRI with its path-id), at most `ribinspect.SelectionBatchMax` questions per command and each command bounded by `ribevents.GateLookupTimeout`, through the plugin's command dispatch (`DispatchCommandArgs`, the route `ribevents.GateDispatch` takes, which works internal and forked alike), to the hidden `bgp-rib` command `request bgp rib query-selected`. This child owns that command in `bgp-rib` (decided by the main session on 2026-12-15): a hidden plugin command whose handler reads one word, the JSON question batch, so it is declared as `docs/architecture/plugin/rib-storage-design.md`, "Declared grammar of the RIB and Adj-RIB-In requests", binds every `request bgp rib` command whose handler reads words, following `request bgp adj-rib-in eligibility`: a node `query-selected` under `request bgp rib` in `ze-rib-cmd.yang`, beside `flowspec-gate`, hidden by `ze:hidden`, its batch word a `leaf query` of type string with length `1..16777216` (an undeclared string is capped at 1024 bytes, so a real batch would be refused, and the whole Adj-RIB-In answer with it); `bgp-cmd-rib`'s builtin proxy serves the node through a `positionalCommands` entry that hands the plugin the bound `query` value (`positionalArgs`); `bgp-rib` names the command in its `commandDecls` by that node's path; and `bgp-adj-rib-in` sends it with pre-split words (`DispatchCommandArgs`), which the dispatcher judges against that node. It is not a node of `ze-rib-api.yang` beside child 5's `query-routes`, whose handler reads pipes, not words. The dispatcher authorizes a plugin command as a write, so a user whose profile is the built-in `read-only` who types it is refused and nothing reaches `bgp-rib`, as child 5 AC-16 states for `query-routes`, while `bgp-adj-rib-in` reaches it by its `cli:` send grant. `bgp-rib` answers one value per question, in question order: `true` when the path it holds under that identity is in its selection (winner or multipath member), `false` when it holds that path unselected or holds no path under that identity (BGP selected nothing of it). The question and answer types and the batching client live in `internal/component/bgp/ribinspect` (C-4), which both plugins import, so neither imports the other. **Errors, never defaults.** When `bgp-rib` cannot answer (stopped or not running, the command undeclared, a dispatch error, a timeout, a status other than `done`, an answer count that differs from the question count), the view refuses the whole answer with a problem (the BGP selection of the stored paths could not be read), a why (the cause the batch returned, naming `bgp-rib`) and a fix for that cause (`ze doctor`, which reports a stopped `bgp-rib` under `doctor-plugin-stopped`; for a timeout, the operator's line, run again), and never writes `false`; `\| count`, `\| status` and `\| summary`, which write no row, ask nothing. The two stores apply one UPDATE at different moments (the receive store before `bgp-rib` elects), so a row read in that window reports the state `bgp-rib` held for that identity when it answered, which is BGP's selection at that moment. **Adj-RIB-In `hidden`.** `true` with child 5 C-4's reason `validation-ineligible` on a path the receive gate holds ineligible (a retained `Ineligible` path) and `import-policy-denied` on a path RFC 7947 retention holds (`filtered`), the two of C-4's reasons whose fact this store records; else `false` with `hidden-reason` `null`. **Pre-policy rows.** `selected`, `hidden` and `hidden-reason` are JSON `null`, under child 3's E-1 and E-2 exception for a view whose rows precede the protocol's own selection (`plan/release/features/spec-show-rib-3-sysrib.md`): import policy has not judged these paths, and no exact later fact exists to derive the keys from (see (c)). (b) is set aside: `false` on a path BGP chose, or `hidden` `false` on a path import policy denied, is a silently wrong value (`ai/rules/principles.md`), and child 5 C-8's `false` fits injected rows that nothing elects, not these. (c) is set aside because the absence is not exact: the pre-policy store keys a path by `prePolicyPathKey` (decoded identity string and path-id, per owner, connection and family, `pre_policy_store.go`) while the Adj-RIB-In store keys it by `compactRouteKey` (family, path-id, prefix, NLRI handle) under the peer address (`compact_key.go`); and a path can be absent from the Adj-RIB-In store for reasons other than import policy: a peer with `rib to disable` stores nothing (`source_state.go`, `ribToDisable`), an RPKI reject removes the installed route (`removeInstalled`, defined in `rib_eligibility.go`, which `rib_validation.go` `applyToInstalled` and `applyDecision` call on a reject decision), the retirement or cleanup of a validation connection removes its paths (`retained_validation.go` `retireValidationConnectionLocked`, `cleanupValidationConnectionLocked`, each calling `removeInstalled`), and a received withdrawal removes the path (`received_peer.go` `removeReceivedLocked`, calling `removeInstalled`), an UPDATE the reactor treats as withdraw under RFC 7606 reaches the store as a withdrawal (`reactor/reactor_notify.go`, the treat-as-withdraw delivery of `processValidatedMessage`), and the pre-policy store observes an UPDATE synchronously in the reactor before import (`reactor/import_observation.go`, `observeBeforeImport`) while the Adj-RIB-In store applies the event later, so a path still in flight is absent from it |
| C-4 | Where the filters of `path`, `regexp`, `community`, `origin`, `community-list` and `as-path-list` live, which `bgp-rib` already runs (`rib_pipeline.go` `newPathFilter`, `newCommunityFilter`, `poolContainsCommunity`; `rib_pipeline_predicate.go` `asPathRegexpMatch`; `rib_pipeline_policy.go` `bindInspectionPolicies`, `inspectionRun.matches`, `inspectionFilter`; child 5 C-6 adds `origin`) | (a) one copy each, shared: the predicates in core leaves, the configured-list filters in one component package both plugins call. (b) a second copy in `bgp-adj-rib-in` | (a), decided by the main session on 2026-12-15 after the second design judge: a second copy is duplicated functionality (`ai/rules/principles.md`, "Every fact MUST be declared once"). **Predicates over attribute values** move to core leaves, which import no component (`docs/architecture/wire/README.md`): `internal/core/bgp/aspathmatch` gains the regexp match over an AS path (`[]uint32`, formatted as `asPathRegexpMatch` formats it today), beside `Pattern.Matches` and `CompileRegexp`, which `path` and `regexp` already use; one new core package, `internal/core/bgp/attrmatch`, holds the COMMUNITIES membership test over the attribute value (`poolContainsCommunity` today) and the ORIGIN match (the words `igp`, `egp`, `incomplete` against the ORIGIN value, RFC 4271 Section 4.3). `bgp-rib`'s `path`, `regexp` and `community` filters call them, their own copies deleted. This child owns the `attrmatch` ORIGIN predicate, which keeps child 5 AC-11's rule that a path carrying no ORIGIN matches no value, and the `bgp-rib` call sites of the other shared filters (`path`, `regexp`, `community`, `community-list`, `as-path-list`) (decided by the main session on 2026-12-15, children 4, 5, 6 and 11 to 14 landing in one commit, A-1, and this child already changing `internal/component/bgp/plugins/rib`). The `origin` filter's call site in `bgp-rib` is child 5's (its C-6 and AC-11), which compares the ORIGIN word through `attrmatch`; this child does not own it. **Configured-list filters** (`community-list`, `as-path-list`) evaluate the operator's policy lists through the policy component (`policy.CompileWhen` over `policychain.MatchConditions`, judged on a `policyview.View` of the route's attributes), so they cannot live in core; they move to one component package, `internal/component/bgp/ribinspect`, which takes the configured `*policy.Registry`, a list kind and a name, compiles the match, refuses an unknown name listing the names held (`unknownInspectionListRefusal` today), and judges a route from its wire attributes; `bgp-rib` and `bgp-adj-rib-in` both call it. **How `bgp-adj-rib-in` obtains the lists**, as `bgp-rib` does: `bgp-rib` declares `policy` in its registry `ConfigReads` (`rib/register.go`), Stage 1 joins it to the roots the plugin receives (`plugin/server` `joinConfigReads`), its config parse reads the `policy` section with `policy.RegistryFromSection` (`config_tx.go` `parseRIBConfigSections`, an omitted root keeping its definitions), and apply stores it in `inspectionPolicy`, an `atomic.Pointer[policy.Registry]` the walk loads (`rib.go`, `config_tx.go`). `bgp-adj-rib-in` declares `policy` in its registry `ConfigReads` (`adj_rib_in/register.go`), its config transaction (`sdk.NewConfigTx` over `parsePrePolicyConfig` and `inputs.install`, `rib.go`) reads the `policy` section the same way, and its install stores the registry in an atomic pointer its two views load, so a reload that changes a list reaches both views at apply |

## Implementation Steps

0. **Phase: shared filters** -- move the `path`, `regexp`, `community` and `origin` predicates to `aspathmatch` and `attrmatch` and the list filters to `ribinspect`, `bgp-rib` calling them with its own copies deleted (C-4); `bgp-adj-rib-in` reads the `policy` root.
   - Tests: `TestASPathRegexpMatch`, `TestCommunityMembership`, `TestOriginMatch`, `TestInspectionListFilter`, `TestAdjRIBInReadsPolicyLists`, the unchanged `bgp-rib` pipeline tests
1. **Phase: fixes and rows** -- convert every fix and problem text; give every pre-policy refusal its why and fix; delete the "moved" branches (C-2); read every shared `| limit` key and the BGP keys (C-1, `TestAdjRIBInSharedKeys`, `TestAdjRIBInBGPKeys`), with the `stale` and pre-policy `rpki` refusals; write the two views' rows to the Adj-RIB-In row contract; add `request bgp rib query-selected` and ask it after the walk (C-3).
   - Tests: `TestAdjRIBInFixesNameShowRib`, `TestAdjRIBInFixesParse`, `TestAdjRIBInLimitTable`, `TestAdjRIBInFormerFilterOperationRefused`, `TestSelectedOriginNativeMismatchFix`, `TestAdjRIBInRowsCarryCoreKeys`, `TestPrePolicyRowsCarryCoreKeys`, `TestAdjRIBInStaleAndPrePolicyRPKIRefusal`, `TestQuerySelectedAnswersSelection`, `TestAdjRIBInSelectedFromBGPRib`, `TestAdjRIBInSelectionUnavailableRefused`
2. **Phase: tests, comments, page** -- convert `answerOf`, the `adj_rib_in` tests, the reactor tests and comments, and the sections of AC-11; in one commit with children 4, 5, 6, 12, 13, 14 (A-1).
   - Tests: the converted tests, `show-rib-bgp-adj-rib-in-fixes`, `show-rib-bgp-adj-rib-in-fixes-forked`; verify with the AC-10 grep

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-19 each at file:line |
| No duplication | No second copy of a filter `bgp-rib` runs (AC-18) |
| Errors, never defaults | No `selected` `false` written for an unanswered question; no `false` on a pre-policy row (C-3) |
| Correctness | Every fix parses and runs |
| Naming | No `show bgp rib`, no `\| sent` |
| Data flow | `bgp-adj-rib-in` reached only through the forward |
| Operator errors | Every refusal names a problem, a why and a living fix (I-6) |
| Rule: no-layering | No text recognises a former spelling |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Fixes on `show rib bgp` | `TestAdjRIBInFixesNameShowRib`, `TestAdjRIBInFixesParse` |
| No `show bgp rib` | AC-10 grep |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | Unchanged: the canonical line is authorized before the forward (child 2) |
| Input validation | Every shared key's value validated by its kind before dispatch (`routing-table` for `table`) |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior; if misunderstood -> RESEARCH |
| A decision of the umbrella does not fit | DESIGN of the umbrella |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- A fix text is a command line, so its proof is parsing it, not reading it.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Convert and reorder the fixes here | Scripted rename by child 14 | The order of `\| limit` changes, and each fix needs a parse proof |

## Known Limitations
- The Adj-RIB-In views answer every shared key and every BGP key whose fact the store holds (C-1). `| limit stale` on both views and `| limit rpki` on the pre-policy view have no fact in the store and get this child's refusal, whose why names the missing fact and whose one fix is the line on `| received`, which holds it (`ze show rib bgp | limit stale gr | received`, `ze show rib bgp | limit rpki invalid | received`).
- Pre-policy rows carry `selected`, `hidden` and `hidden-reason` as JSON `null` (C-3): the store holds paths before import policy, and no exact fact tells which of them import policy later denied.
- `selected` on an Adj-RIB-In row needs `bgp-rib`: without an answer from it the view refuses the whole line rather than write a value (C-3).

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-19 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/bgp/plugins/adj_rib_in/`, `./le test unit pkg path ./internal/component/bgp/plugins/rib/`, `./le test unit pkg path ./internal/component/bgp/ribinspect/`, `./le test unit pkg path ./internal/core/bgp/aspathmatch/`, `./le test unit pkg path ./internal/core/bgp/attrmatch/`, `./le test unit pkg path ./internal/component/bgp/reactor/`, `./le test unit pkg path ./internal/component/bgp/plugins/cmd/rib/`, `./le test unit pkg path ./internal/le/interoplab/bgp/`, `./le test unit pkg path ./internal/le/site/terminaldemo/`, `./le test functional plugin`, and the interop scenarios whose checkers AC-14 converts
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit:** the main session commits the set; this child's implementation commit is shared with children 4, 5, 6, 12, 13, 14

---

## Implementation Summary

### What Was Implemented
- Landed in shared commit `e78b5dc8b7` (`bgp, bmp, rib: move BGP, BMP, and Adj-RIB-In onto show rib`) and companion design-decision amendment `8ddfc7d5e3` (`docs/architecture/api/commands.md`):
  - **Shared filter predicates and configured-list evaluator (C-4, AC-18, AC-19):**
    - Extended `internal/core/bgp/aspathmatch/aspathmatch.go` with `FlattenASPath`, `FlattenWireASPath`, and `RegexpMatcher` (`NewRegexpMatcher`, `RegexpMatcher.Matches`) with zero `internal/component` imports.
    - Created core leaf `internal/core/bgp/attrmatch/attrmatch.go` holding `WireContainsCommunity`, `WireAttrsContainCommunity`, `ParseOrigin`, `MatchOrigin`, `MatchOriginWire`, and `WireAttrsMatchOrigin` (absent ORIGIN matches no value, including `OriginIGP`).
    - Created `internal/component/bgp/ribinspect/list_filter.go` (`ListKind`, `ParseListKind`, `IsInspectionListFilter`, `ListFilter`, `CompileListFilter`, `Evaluator`) and `selection.go` (`CommandQuerySelected`, `SelectionBatchMax`, `SelectionQuery`, `SelectionAnswer`, `SelectionQueryError`, `QuerySelectedBatch`, `AnswerSelection`).
    - Converted `internal/component/bgp/plugins/rib` (`rib_pipeline.go`, `rib_pipeline_filters.go`, `rib_pipeline_policy.go`) to call `aspathmatch`, `attrmatch`, and `ribinspect`; deleted `poolContainsCommunity`, `asPathRegexpMatch`, and the duplicate inspection-policy compiler.
    - Added `ConfigReads: []string{policy.RootName}` in `internal/component/bgp/plugins/adj_rib_in/register.go` (`init`) and policy-registry parsing/atomic install in `pre_policy_config.go` (`parseAdjRIBInConfigSections`, `newAdjRIBInConfigTx`).
  - **Batch BGP selection query (C-3, AC-17):**
    - Added hidden YANG node `request > bgp > rib > query-selected` (`ze:hidden true`, `ze:command "ze-bgp:rib-query-selected"`, `leaf query` length `1..16777216`) in `internal/component/bgp/plugins/cmd/rib/yang/ze-rib-cmd.yang` and `positionalCommands` entry in `internal/component/bgp/plugins/cmd/rib/rib.go`.
    - Implemented `querySelectedCommand`, `queryPathSelected`, and `queryFlowSpecSelected` in `internal/component/bgp/plugins/rib/rib_query_selected.go`, registered internal-only command guard in `rib/register.go` (`init`), and added `cli:request bgp rib query-selected` to `adjRIBInBusSends` (`adj_rib_in/register.go`).
    - `queryRoutes` (`adj_rib_in/rib_commands.go`) releases `r.mu.RUnlock()` before dispatching `ribinspect.QuerySelectedBatch` after the walk, fails closed via `selectionUnavailableRefusal` (never writes `selected: false` on error), and skips querying on `| count` and `| status`.
  - **Unified row contract, living fixes, shared and BGP `| limit` keys, and no-layering cleanup (C-1, C-2, AC-1..AC-16):**
    - Created `internal/component/bgp/plugins/adj_rib_in/query_filters.go` (`parseAttrLimit`, `parseRPKILimit`, `missingFactLimitRefusal`, `undeclaredShowRIBOperationRefusal`, `unsupportedSharedViewRefusal`, `selectionUnavailableRefusal`, `countEnvelopeRows`, `rebuildShowRIBLine`).
    - Updated `rib_commands.go`, `pre_policy_view.go`, `rib.go`, `register.go`, `register_doctor_codes.go`, `replay_failure_decls.go`, and `reactor/selected_origin.go` (`selectOrigin`): all fixes name `ze show rib bgp` with every `| limit` before the view, every pre-policy refusal returns `*opererr.Error` with problem/why/fix, former bare filter operations (`peer`, `family`, `prefix`, `exact`, `covering`) return the generic undeclared-operation refusal, both views answer every shared and supported BGP `| limit` key, and both views emit the 14-key `show rib` row + E-5 envelope (`selected`, `hidden`, `hidden-reason`, `routes-selected` JSON `null` on `| pre-policy`).
    - Registered internal-only plumbing commands (`query-routes`, `query-pre-policy`, `query-status`) via `command.RegisterInternalOnlyCommand` in `adj_rib_in/register.go` (`init`).
    - Converted every Adj-RIB-In row reader and reactor test (`adj_rib_in/*_test.go`, `reactor/*_test.go`, `cmd/rib/*_test.go`, `internal/le/interoplab/bgp/{check_rfc7947_filtered,check_rpki_reload,helper}.go`, `internal/le/site/terminaldemo/{validate_rpki,validate_policy_evidence}.go`, `demos/terminal/`).
    - Added live functional tests `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` and `test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci`.

### Bugs Found/Fixed
- Review Gate R1 on `e78b5dc8b7` caught shared-view refusals (`| hidden`, `| best`, `| ecmp`, `| totals`, `| histogram` on `| adj-rib-in` / `| pre-policy` falling through to `undeclaredShowRIBOperationRefusal`) and six pipe post-processing/filter edge cases (left-to-right `| first`/`| last`/`| match` order, post-processed `selection-totals.prefix-count`, multi-word `| match`, repeatable `community`/`community-list`/`as-path-list`, disabled-RPKI refusal, zero-count refusal, and whitespace quoting in `rebuildShowRIBLine`). All were fixed in `e78b5dc8b7` and covered by `TestAdjRIBInSharedViewRefusal` and `TestAdjRIBInPipePostProcessAndFilterEdgeCases` (`internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go`).

### Documentation Updates
- `docs/architecture/plugin/rib-storage-design.md` (updated in `e78b5dc8b7`):
  - "Declared grammar of the RIB and Adj-RIB-In requests": lists `query-selected` with its 16 MiB `leaf query`, `positionalCommands` entry, `cli:request bgp rib query-selected` batching (`ribinspect.SelectionBatchMax`, `ribevents.GateLookupTimeout`), and hidden query forwarding through `request bgp rib provider-query` (`forwardRibRoutes`); anchors `internal/component/bgp/plugins/cmd/rib/rib.go` and `internal/component/bgp/ribinspect/selection.go`.
  - "Opt-in original received routes": updated to `show rib bgp | pre-policy`, `| limit` before view, shared + BGP limit keys (`table`, `longer`, `next-hop`, `aspathmatch`, `attrmatch`, `ribinspect`, `ConfigReads`), 14-key unified row contract, E-5 counters, `null` pre-policy fields, and `query-selected`; anchors `pre_policy_view.go`, `query_filters.go`, and `import_observation.go`.
  - "Validation eligibility" and "The longest-match read": updated to `show rib bgp | limit longest-match` on both `| adj-rib-in` and `| pre-policy`; anchors `rib_commands.go` (`resolveLongestMatchLocked`, `admitsLongestMatch`) and `pre_policy_view.go` (`filterPrePolicyLongestMatch`).
- `docs/architecture/api/commands.md` (updated in `8ddfc7d5e3`): Design decisions "Uniform route payload shape and pipe lookup" row (amended 2026-12-17) updated for the approved departure to the 14-key unified `show rib` row layout with BGP facts under `attributes`.
- `docs/guide/plugins.md` (updated in `e78b5dc8b7`): updated `bgp-adj-rib-in` plugin table row with `ConfigReads` `policy` and `cli:request bgp rib query-selected`, and `show rib bgp | limit community-list`.
- `internal/component/bgp/README.md`, `internal/core/bgp/README.md`, `docs/architecture/wire/README.md`, and `internal/component/bgp/plugins/rib/README.md`: updated in `e78b5dc8b7` to document `ribinspect`, `attrmatch`, `aspathmatch` evaluation, and `request bgp rib query-selected`.
- `./bin/le-show-rib/le doc check all`: all in-repo checks passed (YANG/handler contract 574 commands, usage contract, help shape, source anchors, rules render/round-trip/gate-map/format/digest, discovery indexes, doc hierarchy/coverage, 3189 digest anchors); only sibling-repo `../wiki` and `../gh-pages` stats were blocked by the subagent filesystem sandbox.

### Deviations from Plan
- **AC-13 `selection-totals` keys:** `prePolicyStore.show` (`internal/component/bgp/plugins/adj_rib_in/pre_policy_view.go`) keeps `"selection-totals"` holding `prefix-count` and `path-count` alongside E-5's `routes-total`, `prefixes-total`, and `routes-selected` (`null`), rather than emptying `selection-totals`. Before this change `selection-totals` carried only those two keys, so dropping them would have left an empty object `{}`; `pre_policy_store_test.go`, `docs/architecture/plugin/rib-storage-design.md`, `docs/guide/command-reference.md`, and `spec-show-rib-5-bgp-rib` AC-19 all record preserving `prefix-count` and `path-count` in `selection-totals` on `| pre-policy`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Convert `bgp-adj-rib-in` refusal fixes and problem texts to `ze show rib bgp ...` with every `\| limit` before view; every pre-policy refusal gains why and fix | Done | `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` (`adjRIBInStatusLimits`, `readPeerLimit`, `parsePositiveCountArg`, `parseAdjRIBInQueryPipes`), `pre_policy_view.go` (`readPrePolicySelection`, `prePolicyStore.snapshot`, `queryPrePolicyCommand`), `query_filters.go` (`parseAttrLimit`, `parseRPKILimit`, `missingFactLimitRefusal`, `rebuildShowRIBLine`) | Verified by `TestAdjRIBInFixesNameShowRib` and `TestAdjRIBInFixesParse` |
| Convert `bgp-adj-rib-in` doctor codes and replay failure fixes to `ze show rib bgp \| adj-rib-in` / `\| status` | Done | `internal/component/bgp/plugins/adj_rib_in/register_doctor_codes.go` (`fixShowAdjRIBIn`, `doctorDiagnosticCodes`), `replay_failure_decls.go` (`fixShowAdjRIBInStatus`, `replayRoutesFailureDecls`) | Verified by `TestAdjRIBInFixesNameShowRib` and `TestAdjRIBInFixesParse` |
| Answer every shared `\| limit` key (`family`, `longest-match`, `covering`, `longer`, `exact`, `prefix`, `next-hop`, `table`) and supported BGP keys on both views; refuse `stale` on both and `rpki` on pre-policy with living `\| received` fix | Done | `internal/component/bgp/plugins/adj_rib_in/query_filters.go` (`parseAttrLimit`, `parseRPKILimit`, `missingFactLimitRefusal`), `rib_commands.go` (`admitsSelection`, `parseAdjRIBInQueryPipes`), `pre_policy_view.go` (`readPrePolicySelection`, `admitsPath`, `filterPrePolicyLongestMatch`) | Verified by `TestAdjRIBInLimitTable`, `TestAdjRIBInSharedKeys`, `TestAdjRIBInBGPKeys`, and `TestAdjRIBInStaleAndPrePolicyRPKIRefusal` |
| Delete former single-key filter recogniser ("moved under \| limit") | Done | `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` (`parseAdjRIBInQueryPipes`), `pre_policy_view.go` (`readPrePolicySelection`), `query_filters.go` (`undeclaredShowRIBOperationRefusal`) | Returns generic `undeclaredShowRIBOperationRefusal`; verified by `TestAdjRIBInFormerFilterOperationRefused` |
| Emit unified 14-key `show rib` rows and E-5 envelope on `\| adj-rib-in` and `\| pre-policy`; batch-query `bgp-rib` `selected` via `request bgp rib query-selected` | Done | `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` (`queryRoutes`), `pre_policy_view.go` (`prePolicyStore.show`, `prePolicyViewPath.row`), `internal/component/bgp/plugins/rib/rib_query_selected.go` (`querySelectedCommand`, `queryPathSelected`), `internal/component/bgp/ribinspect/selection.go` (`QuerySelectedBatch`, `AnswerSelection`) | Verified by `TestAdjRIBInRowsCarryCoreKeys`, `TestPrePolicyRowsCarryCoreKeys`, `TestAdjRIBInSelectedFromBGPRib`, `TestAdjRIBInSelectionUnavailableRefused`, and `TestQuerySelectedAnswersSelection` |
| Move `path`/`regexp`/`community`/`origin` predicates to `aspathmatch`/`attrmatch` and configured-list filters to `ribinspect`; `bgp-adj-rib-in` reads `policy` via `ConfigReads` | Done | `internal/core/bgp/aspathmatch/aspathmatch.go` (`FlattenASPath`, `FlattenWireASPath`, `RegexpMatcher`), `internal/core/bgp/attrmatch/attrmatch.go` (`WireContainsCommunity`, `WireAttrsContainCommunity`, `ParseOrigin`, `MatchOrigin`, `MatchOriginWire`, `WireAttrsMatchOrigin`), `internal/component/bgp/ribinspect/list_filter.go` (`CompileListFilter`, `Evaluator`), `adj_rib_in/register.go` (`init`), `adj_rib_in/pre_policy_config.go` (`parseAdjRIBInConfigSections`, `newAdjRIBInConfigTx`), `rib/rib_pipeline.go`, `rib/rib_pipeline_policy.go` | Verified by `TestASPathRegexpMatch`, `TestCommunityMembership`, `TestOriginMatch`, `TestInspectionListFilter`, and `TestAdjRIBInReadsPolicyLists` |
| Convert reactor refusal fix, comments, and tests to `show rib bgp`, `\| advertised`, `request bgp rib query-routes`, and child 5 nested `attributes` row | Done | `internal/component/bgp/reactor/selected_origin.go` (`selectOrigin`), `import_observation.go` (`importSessionOf`), `llgr_lifecycle_writer_test.go`, `llgr_down_writer_test.go`, `reactor_readvertise_selected_test.go`, `bound_legacy_wire_test.go`, `relay_recovery_test.go` | Verified by `TestSelectedOriginNativeMismatchFix`, `reactor` unit suite, and AC-10 zero-hit grep |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestAdjRIBInFixesNameShowRib` (`adj_rib_in/show_rib_spec11_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | Every refusal across `query-routes`, `query-pre-policy`, and `query-status` returns `*opererr.Error` with problem, why, and `ze show rib bgp` fix (`\| limit` before view) |
| AC-2 | Done | `register_doctor_codes.go` (`fixShowAdjRIBIn`, `doctorDiagnosticCodes`), `replay_failure_decls.go` (`fixShowAdjRIBInStatus`), `TestAdjRIBInFixesNameShowRib` | Doctor code and replay failure fixes name `ze show rib bgp \| adj-rib-in` and `ze show rib bgp \| adj-rib-in \| status` |
| AC-3 | Done | `TestAdjRIBInFixesParse` (`adj_rib_in/show_rib_spec11_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | Every fix parses cleanly through `command.ReadDispatchLineWith(..., showRIBTestResolver)` with zero residual refusal |
| AC-4 | Done | `internal/component/bgp/plugins/adj_rib_in/rib_shape_test.go` (`answerOf`), `rfc7947_filtered_test.go` | Drives `show rib bgp \| adj-rib-in ...` through the live `show rib` registry |
| AC-5 | Done | `TestAdjRIBInLimitTable` (`adj_rib_in/show_rib_spec11_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | `table default` keeps rows and counts, `table blue` answers empty and 0, `table nosuch` is refused by the `routing-table` kind |
| AC-6 | Done | `TestAdjRIBInFormerFilterOperationRefused` (`adj_rib_in/show_rib_spec11_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | Former bare filter ops return generic `undeclaredShowRIBOperationRefusal` (`show command help "show rib"`), with no "moved" hint |
| AC-7 | Done | `test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci` | Forked `bgp-adj-rib-in` and forked `bgp-rib` match in-process answers and refusals |
| AC-8 | Done | `internal/component/bgp/reactor/selected_origin.go` (`selectOrigin`), `TestSelectedOriginNativeMismatchFix` (`reactor/selected_origin_writer_test.go`) | Unchanged problem and why, fix `ze show rib bgp` |
| AC-9 | Done | `reactor/llgr_lifecycle_writer_test.go` (`llgrWriterRoutes`), `llgr_down_writer_test.go`, `reactor_readvertise_selected_test.go` (`showSentRowsForPeer`), `bound_legacy_wire_test.go` (`ribCount`), `relay_recovery_test.go` | Uses `show rib bgp \| limit peer <p> \| received`/`\| advertised`, `request bgp rib query-routes`, and nested `attributes` |
| AC-10 | Done | `git grep -n 'show bgp rib' -- internal/component/bgp/plugins/adj_rib_in internal/component/bgp/reactor` returned 0 hits | No `show bgp rib` or `\| sent` BGP view remains in either directory |
| AC-11 | Done | `docs/architecture/plugin/rib-storage-design.md` ("Opt-in original received routes", "Validation eligibility", "Declared grammar of the RIB and Adj-RIB-In requests", "The longest-match read") | All four sections updated with `show rib bgp`, `\| limit table`, row contract, `provider-query` forward, and `query-selected` 16 MiB `leaf query` |
| AC-12 | Done | `TestAdjRIBInRowsCarryCoreKeys` (`adj_rib_in/show_rib_spec11_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | All 5 path types, exact 14 core keys + `attributes`, `validation-ineligible` and `import-policy-denied`, E-5 counters |
| AC-13 | Done | `TestPrePolicyRowsCarryCoreKeys` (`adj_rib_in/show_rib_spec11_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | 14 core keys, `selected`/`hidden`/`hidden-reason`/`routes-selected` JSON `null` (never `false`), `coverage` and `selection-totals` kept (see Deviations) |
| AC-14 | Done | `adj_rib_in/*_test.go`, `reactor/rfc7947_filtered_*_test.go`, `cmd/rib/{rib_stage3,adj_rib_in_nodes}_test.go`, `internal/le/interoplab/bgp/{check_rfc7947_filtered,check_rpki_reload,helper}.go`, `internal/le/site/terminaldemo/{validate_rpki,validate_policy_evidence}.go`, `demos/terminal/` | All readers read core top-level keys + nested `attributes`; `helper.go` uses canonical `show rib \| limit protocol bgp \| adj-rib-in` under `cli:show rib \| limit protocol bgp` |
| AC-15 | Done | `TestAdjRIBInSharedKeys` (`adj_rib_in/show_rib_spec11_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | All 8 shared `\| limit` keys work on both `\| adj-rib-in` and `\| pre-policy` |
| AC-16 | Done | `TestAdjRIBInBGPKeys` and `TestAdjRIBInStaleAndPrePolicyRPKIRefusal` (`adj_rib_in/show_rib_spec11_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | All supported BGP keys answered through shared `aspathmatch`/`attrmatch`/`ribinspect`; `stale` on both and `rpki` on pre-policy refused with `ze show rib bgp ... \| received` |
| AC-17 | Done | `TestAdjRIBInSelectedFromBGPRib`, `TestAdjRIBInSelectionUnavailableRefused` (`adj_rib_in/show_rib_spec11_test.go`), `TestQuerySelectedAnswersSelection` (`rib/show_rib_query_selected_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci` | Batch query after unlock, fail closed on stopped/timeout/bad status/short answer, skipped on `\| count`/`\| status`, forked parity |
| AC-18 | Done | `aspathmatch/aspathmatch_test.go`, `attrmatch/attrmatch_test.go`, `ribinspect/ribinspect_test.go`, `rib/rib_pipeline.go`, `rib/rib_pipeline_filters.go`, `rib/rib_pipeline_policy.go` | Single shared implementation; `poolContainsCommunity`/`asPathRegexpMatch`/duplicate compiler deleted from `rib`; 0 `internal/component` imports under `internal/core/bgp` |
| AC-19 | Done | `TestAdjRIBInReadsPolicyLists` (`adj_rib_in/show_rib_spec11_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci`, `test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci` | `ConfigReads` carries `policy` (never `ConfigRoots`); live reload adds `cl2` and removes `cl1` cleanly |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestAdjRIBInFixesNameShowRib` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestAdjRIBInFixesParse` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestAdjRIBInLimitTable` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestAdjRIBInSharedKeys` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestAdjRIBInBGPKeys` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestAdjRIBInFormerFilterOperationRefused` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestSelectedOriginNativeMismatchFix` | Done | `internal/component/bgp/reactor/selected_origin_writer_test.go` | Exact name |
| `TestAdjRIBInRowsCarryCoreKeys` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestPrePolicyRowsCarryCoreKeys` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestAdjRIBInSelectedFromBGPRib` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestAdjRIBInSelectionUnavailableRefused` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestAdjRIBInStaleAndPrePolicyRPKIRefusal` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `TestQuerySelectedAnswersSelection` | Done | `internal/component/bgp/plugins/rib/show_rib_query_selected_test.go` | Exact name |
| `TestASPathRegexpMatch` | Done | `internal/core/bgp/aspathmatch/aspathmatch_test.go` | Exact name |
| `TestCommunityMembership` | Done | `internal/core/bgp/attrmatch/attrmatch_test.go` | Exact name |
| `TestOriginMatch` | Done | `internal/core/bgp/attrmatch/attrmatch_test.go` | Exact name |
| `TestInspectionListFilter` | Done | `internal/component/bgp/ribinspect/ribinspect_test.go` | Exact name |
| `TestAdjRIBInReadsPolicyLists` | Done | `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Exact name |
| `show-rib-bgp-adj-rib-in-fixes` | Done | `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | Functional wiring test |
| `show-rib-bgp-adj-rib-in-fixes-forked` | Done | `test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci` | Forked functional test |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/bgp/plugins/adj_rib_in/{query_filters.go,rib_commands.go,pre_policy_view.go,pre_policy_config.go,rib.go,register.go,register_doctor_codes.go,replay_failure_decls.go,show_rib_spec11_test.go,*_test.go}` | Done | Inside declared subsystem `internal/component/bgp/plugins/adj_rib_in` |
| `internal/component/bgp/plugins/rib/{rib_query_selected.go,show_rib_query_selected_test.go,rib_pipeline.go,rib_pipeline_filters.go,rib_pipeline_policy.go,rib_pipeline_predicate.go,rib.go,rib_commands.go,register.go,README.md}` | Done | Inside declared subsystem `internal/component/bgp/plugins/rib` |
| `internal/component/bgp/ribinspect/{list_filter.go,selection.go,ribinspect_test.go}` | Done | Inside declared subsystem `internal/component/bgp/ribinspect` |
| `internal/core/bgp/aspathmatch/{aspathmatch.go,aspathmatch_test.go}` and `internal/core/bgp/attrmatch/{attrmatch.go,attrmatch_test.go}` | Done | Inside declared core leaf subsystems |
| `internal/component/bgp/plugins/cmd/rib/{rib.go,yang/ze-rib-cmd.yang,positional_commands_test.go,rib_stage3_test.go,adj_rib_in_nodes_test.go}` | Done | Inside declared subsystem `internal/component/bgp/plugins/cmd/rib` |
| `internal/component/bgp/reactor/{selected_origin.go,selected_origin_writer_test.go,import_observation.go,import_observation_test.go,llgr_*_test.go,reactor_readvertise_selected_test.go,bound_legacy_wire_test.go,relay_recovery_test.go,rfc7947_filtered_*_test.go}` | Done | Inside declared subsystem `internal/component/bgp/reactor` |
| `internal/le/interoplab/bgp/{check_rfc7947_filtered.go,check_rpki_reload.go,helper.go}`, `internal/le/site/terminaldemo/{validate_rpki.go,validate_policy_evidence.go}`, and `demos/terminal/` | Done | Inside declared subsystems and AC-14 demo transcripts |
| `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` and `test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci` | Done | Planned functional and wiring tests |
| `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/commands.md`, `docs/guide/plugins.md`, `internal/component/bgp/README.md`, `internal/core/bgp/README.md`, `docs/architecture/wire/README.md` | Done | Planned documentation updates (AC-11, checklist rows 4, 5, 12, 15, 17, departed pages) |

### Audit Summary
- **Total items:** 19 ACs, 18 TDD unit tests, 2 functional `.ci` tests, 6 assumptions, 6 doc surfaces
- **Done:** 19 ACs, 18 unit tests, 2 `.ci` tests, 6 assumptions confirmed, 6 doc surfaces updated
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`selection-totals` keeps `prefix-count`/`path-count`, recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Every `bgp-adj-rib-in` refusal, doctor fix, replay fix, and reactor selected-origin fix names `ze show rib bgp ...` with `\| limit` before view and parses as written | Unit + functional `.ci` | `TestAdjRIBInFixesNameShowRib`, `TestAdjRIBInFixesParse` (`show_rib_spec11_test.go`), `TestSelectedOriginNativeMismatchFix` (`selected_origin_writer_test.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` |
| Both `\| adj-rib-in` and `\| pre-policy` answer every shared `show rib` `\| limit` key (`table`, `longer`, `next-hop`, etc.) and supported BGP keys via shared predicates and live-reloaded `policy` lists, refusing `stale` and pre-policy `rpki` with `\| received` fix | Unit + functional `.ci` (internal and forked) | `TestAdjRIBInLimitTable`, `TestAdjRIBInSharedKeys`, `TestAdjRIBInBGPKeys`, `TestAdjRIBInStaleAndPrePolicyRPKIRefusal`, `TestAdjRIBInReadsPolicyLists`, `TestASPathRegexpMatch`, `TestCommunityMembership`, `TestOriginMatch`, `TestInspectionListFilter`, `show-rib-bgp-adj-rib-in-fixes.ci`, `show-rib-bgp-adj-rib-in-fixes-forked.ci` |
| Both views emit the unified 14-key `show rib` row + E-5 envelope, with `selected` queried in batches from `bgp-rib` (`request bgp rib query-selected`, fail-closed) on `\| adj-rib-in` and JSON `null` on `\| pre-policy` | Unit + functional `.ci` (internal and forked) | `TestAdjRIBInRowsCarryCoreKeys`, `TestPrePolicyRowsCarryCoreKeys`, `TestAdjRIBInSelectedFromBGPRib`, `TestAdjRIBInSelectionUnavailableRefused`, `TestQuerySelectedAnswersSelection`, `show-rib-bgp-adj-rib-in-fixes.ci`, `show-rib-bgp-adj-rib-in-fixes-forked.ci` |
| Former single-key filter recogniser deleted and zero `show bgp rib` / `\| sent` usages remain in `adj_rib_in` and `reactor`; all row readers and reactor tests converted | Unit + functional `.ci` + grep + Linux `.ci` | `TestAdjRIBInFormerFilterOperationRefused`, `show-rib-bgp-adj-rib-in-fixes.ci`, `git grep 'show bgp rib'` over `adj_rib_in` and `reactor` (0 hits), `reactor` unit suite, Linux `filter-wire-batch.ci` and `rpki-revalidate-selected-route.ci` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | All 19 ACs, 18 unit tests, 2 functional `.ci` tests, docs, and departed-page edits landed in `e78b5dc8b7` and `8ddfc7d5e3` | None |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-11-bgp-received-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md` |
| `./le spec review check` | clean |
| Rounds | 2 (R1/R2 on `e78b5dc8b7` plus independent closure inline `/ze-review` + `/ze-review-spec` pass: 0 BLOCKER, 0 ISSUE, 0 NOTE) |
| Reviewer lenses used | wiring + spec completeness (`/ze-review-spec`), logic + security + allocation + style pass + design-documents departure lens (`/ze-review`), test-weakening audit (`./bin/le-show-rib/le test weakened check base e78b5dc8b7~1` CLEAN over 311 test files) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| code-3 | ISSUE | Shared `show rib` views (`hidden`, `best`, `ecmp`, `totals`, `histogram`) on `\| adj-rib-in` / `\| pre-policy` fell through to `undeclaredShowRIBOperationRefusal` | `internal/component/bgp/plugins/adj_rib_in/{rib_commands.go,pre_policy_view.go,query_filters.go}` | Resolved in `e78b5dc8b7` (`unsupportedSharedViewRefusal` + `TestAdjRIBInSharedViewRefusal`); re-verified clean |
| code-5 | ISSUE | Six pipe/filter edge cases (left-to-right post-ops, post-processed `selection-totals.prefix-count`, multi-word `\| match`, repeatable community/list limits, disabled-RPKI refusal, zero-count refusal and whitespace quoting) | `internal/component/bgp/plugins/adj_rib_in/{rib_commands.go,pre_policy_view.go,query_filters.go}` | Resolved in `e78b5dc8b7` (`rowPostOp`, `isRepeatableLimitKey`, `rpkiDisabledRefusal`, `parsePositiveCountArg`, `appendCLIValue` + `TestAdjRIBInPipePostProcessAndFilterEdgeCases`); re-verified clean |

### Run 2+ (Closure inline `/ze-review` + `/ze-review-spec`)
- **Automated pre-checks:** `./bin/le-show-rib/le repo check` (0 issues in Spec 11 files), `./bin/le-show-rib/le test weakened check base e78b5dc8b7~1` (CLEAN across 311 changed test files), `./bin/le-show-rib/le doc check all` (all in-repo checks pass).
- **Prior findings:** `code-3` **resolved** (`query_filters.go` `unsupportedSharedViewRefusal`, `rib_commands.go` `parseAdjRIBInQueryPipes`, `pre_policy_view.go` `readPrePolicySelection`, `TestAdjRIBInSharedViewRefusal`); `code-5` **resolved** (`rib_commands.go` `rowPostOp`/`parsePositiveCountArg`/`applyRowPipePostProcess`, `query_filters.go` `isRepeatableLimitKey`/`rpkiDisabledRefusal`/`appendCLIValue`, `pre_policy_view.go` `prePolicyStore.show`, `TestAdjRIBInPipePostProcessAndFilterEdgeCases`).
- **Design-documents lens:** Both `departs` rows corrected on `main` (`docs/architecture/plugin/rib-storage-design.md`, "Declared grammar of the RIB and Adj-RIB-In requests", in `e78b5dc8b7`; `docs/architecture/api/commands.md`, "Uniform route payload shape and pipe lookup", in `8ddfc7d5e3`). All `agrees` rows hold.
- **Style pass (all 7 checks):** Ran over `query_filters.go`, `rib_commands.go`, `pre_policy_view.go`, `pre_policy_config.go`, `rib_query_selected.go`, `ribinspect/{list_filter.go,selection.go}`, `aspathmatch/aspathmatch.go`, and `attrmatch/attrmatch.go`. No peer-reachable `panic()` (all three panics are internal `BUG:` enum guards), all batches/regexps/lists bounded (`SelectionBatchMax = 1024`, `RegexpBytesMax = 512`, `ListNamesListedMax = 16`, `leaf query` 16 MiB), locks released before IPC (`queryRoutes` calls `r.mu.RUnlock()` before `QuerySelectedBatch`), fail-closed selection query (`querySelectedBatch`, `querySelectedChunk`).
- **Security review:** `query-routes`, `query-pre-policy`, `query-status`, and `query-selected` registered via `command.RegisterInternalOnlyCommand`, hidden in YANG (`ze:hidden true`), write-authorized; `decodeSelectionRequest` bounds `len(req.Queries) <= SelectionBatchMax` before allocation; `appendCLIValue` quotes whitespace.
- **Verdict:** CLEAN — 0 BLOCKER, 0 ISSUE, 0 NOTE.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bgp/plugins/adj_rib_in/query_filters.go` | Yes | `-rw-r--r--@ 1 thomas staff 20518 17 Dec 22:54 internal/component/bgp/plugins/adj_rib_in/query_filters.go` |
| `internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 63755 17 Dec 22:11 internal/component/bgp/plugins/adj_rib_in/show_rib_spec11_test.go` |
| `internal/component/bgp/plugins/rib/rib_query_selected.go` | Yes | `-rw-r--r--@ 1 thomas staff 4708 17 Dec 17:17 internal/component/bgp/plugins/rib/rib_query_selected.go` |
| `internal/component/bgp/plugins/rib/show_rib_query_selected_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 9811 17 Dec 17:17 internal/component/bgp/plugins/rib/show_rib_query_selected_test.go` |
| `internal/component/bgp/ribinspect/{list_filter.go,selection.go,ribinspect_test.go}` | Yes | `list_filter.go` (10241B), `selection.go` (10487B), `ribinspect_test.go` (14785B) |
| `internal/core/bgp/aspathmatch/aspathmatch_test.go` and `internal/core/bgp/attrmatch/{attrmatch.go,attrmatch_test.go}` | Yes | `aspathmatch_test.go` (5833B), `attrmatch.go` (3561B), `attrmatch_test.go` (6523B) |
| `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` and `test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci` | Yes | `show-rib-bgp-adj-rib-in-fixes.ci` (13272B), `show-rib-bgp-adj-rib-in-fixes-forked.ci` (8908B) |
| `website/changes/fragments/show-rib-11-bgp-received.md` | Yes | Created in closure working tree with valid front matter (`spec: show-rib-11-bgp-received`, `topic: BGP`, `feature: bgp-protocol`) and all 6 ordered headings |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1, AC-2, AC-3 | All refusals/doctor/replay fixes name `ze show rib bgp` (`\| limit` before view), have why+fix, and parse cleanly | `TestAdjRIBInFixesNameShowRib` and `TestAdjRIBInFixesParse` (`show_rib_spec11_test.go`), `fixShowAdjRIBIn` (`register_doctor_codes.go`), `fixShowAdjRIBInStatus` (`replay_failure_decls.go`); `adj_rib_in` unit suite green |
| AC-4, AC-8, AC-9, AC-10 | `answerOf`, reactor refusal fix, and reactor tests use `show rib bgp`, `\| advertised`, and `request bgp rib query-routes`; zero `show bgp rib` remains | `answerOf` (`rib_shape_test.go`), `selectOrigin` (`selected_origin.go`), `TestSelectedOriginNativeMismatchFix`, `llgrWriterRoutes` (`llgr_lifecycle_writer_test.go`), `ribCount` (`bound_legacy_wire_test.go`), `relay_recovery_test.go`; `git grep -n 'show bgp rib' -- internal/component/bgp/plugins/adj_rib_in internal/component/bgp/reactor` returned 0 hits |
| AC-5, AC-15, AC-16 | Shared `\| limit` keys and BGP keys answered on both views; `stale` and pre-policy `rpki` refused with `\| received` fix | `TestAdjRIBInLimitTable`, `TestAdjRIBInSharedKeys`, `TestAdjRIBInBGPKeys`, `TestAdjRIBInStaleAndPrePolicyRPKIRefusal`, `parseAttrLimit` and `missingFactLimitRefusal` (`query_filters.go`), `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` |
| AC-6 | Former bare filter ops return generic `undeclaredShowRIBOperationRefusal` with no "moved" hint | `undeclaredShowRIBOperationRefusal` (`query_filters.go`), `TestAdjRIBInFormerFilterOperationRefused`, `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` |
| AC-7, AC-17 | Forked `bgp-adj-rib-in` + `bgp-rib` parity; batch `request bgp rib query-selected` after unlock, fail closed | `QuerySelectedBatch` (`ribinspect/selection.go`), `querySelectedCommand` and `queryPathSelected` (`rib/rib_query_selected.go`), `queryRoutes` (`adj_rib_in/rib_commands.go`), `TestAdjRIBInSelectedFromBGPRib`, `TestAdjRIBInSelectionUnavailableRefused`, `TestQuerySelectedAnswersSelection`, `show-rib-bgp-adj-rib-in-fixes-forked.ci` (passed) |
| AC-11 | Four sections of `docs/architecture/plugin/rib-storage-design.md` updated | Read verified: "Declared grammar of the RIB and Adj-RIB-In requests", "Opt-in original received routes", "Validation eligibility", and "The longest-match read" |
| AC-12, AC-13, AC-14 | 14-key unified row + E-5 envelope on both views (`null` on pre-policy); all readers converted | `queryRoutes` (`rib_commands.go`), `prePolicyStore.show` and `prePolicyViewPath.row` (`pre_policy_view.go`), `TestAdjRIBInRowsCarryCoreKeys`, `TestPrePolicyRowsCarryCoreKeys`, `interoplab/bgp/{check_rfc7947_filtered,check_rpki_reload,helper}.go`, `terminaldemo/{validate_rpki,validate_policy_evidence}.go`, `demos/terminal/` |
| AC-18, AC-19 | Shared predicates in `aspathmatch`/`attrmatch` (0 `internal/component` imports under `internal/core/bgp`), list filters in `ribinspect`, `ConfigReads` `policy` with live reload | `git grep` confirms `poolContainsCommunity`/`asPathRegexpMatch` deleted from `rib/`, 0 `internal/component` imports in `internal/core/bgp/`, `adj_rib_in/register.go` (`ConfigReads`), `TestAdjRIBInReadsPolicyLists`, and `ribinspect`/`aspathmatch`/`attrmatch`/`rib` unit suites green |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `show rib bgp \| adj-rib-in \| first 0` -> refusal -> `show rib bgp \| adj-rib-in \| first 10` | `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | Yes (read file; exercises real daemon, CLI pipe refusal, and living fix) |
| `show rib bgp \| limit table default \| adj-rib-in`, `table blue`, and `table nosuch` | `test/plugin/show-rib-bgp-adj-rib-in-fixes.ci` | Yes (read file; exercises real daemon, `routing-table` value kind, `adj_rib_in` parser, and `query-selected`) |
| Forked `bgp-adj-rib-in` + forked `bgp-rib` (`process separate`) | `test/plugin/show-rib-bgp-adj-rib-in-fixes-forked.ci` | Yes (read file; verifies `"process-mode":"external"`, `cli:request bgp rib query-selected`, `ConfigReads` `policy`, and forked refusals; passed on main thread) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Shared commit `e78b5dc8b7` landed children 4, 5, 6, 11, 12, 13, and 14 together (plus `8ddfc7d5e3` for `commands.md`) |
| A-2 | confirmed | `reactor` unit tests (`fixture_operator_dispatch_test.go`, `llgr_lifecycle_writer_test.go`, `reactor_readvertise_selected_test.go`) dispatch `show rib bgp` and passed |
| A-3 | confirmed | `parseAdjRIBInQueryPipes` and `readPrePolicySelection` handle `\| limit` before view; `TestAdjRIBInFixesParse` passed |
| A-4 | confirmed | `request bgp rib provider-query` forwards all shared `\| limit` keys to `bgp-adj-rib-in`; verified by `TestAdjRIBInLimitTable`, `TestAdjRIBInSharedKeys`, and `show-rib-bgp-adj-rib-in-fixes.ci` |
| A-5 | confirmed | `adjRIBInBusSends` grants `cli:request bgp rib query-selected` (`adj_rib_in/register.go`), `ze-rib-cmd.yang` declares `query-selected` `leaf query` (16 MiB), `cmd/rib/rib.go` (`positionalCommands`) serves it; `show-rib-bgp-adj-rib-in-fixes-forked.ci` passed |
| A-6 | confirmed | `TestQuerySelectedAnswersSelection` (`rib/show_rib_query_selected_test.go`) proves matching for CIDR, multipath, ADD-PATH path-ids, relabeled VPN, and FlowSpec |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| API/RPC and Internal architecture (`docs/architecture/plugin/rib-storage-design.md`, rows 4, 12, 15, 17, departed page) | Read "Declared grammar of the RIB and Adj-RIB-In requests" (`query-selected`, 16 MiB `leaf query`, `positionalCommands`, `provider-query` forward), "Opt-in original received routes" (unified 14-key row, E-5 counters, shared+BGP keys, `ConfigReads`), "Validation eligibility", and "The longest-match read"; matches `rib_query_selected.go`, `query_filters.go`, `pre_policy_view.go`, `ze-rib-cmd.yang` | Yes |
| Departed design decision (`docs/architecture/api/commands.md`, "Uniform route payload shape and pipe lookup") | Read `commands.md` (`8ddfc7d5e3`): amended 2026-12-17 for unified 14-key `show rib` row layout with BGP facts under `attributes` | Yes |
| Plugin inventory and package READMEs (`docs/guide/plugins.md`, `internal/component/bgp/README.md`, `internal/core/bgp/README.md`, `docs/architecture/wire/README.md`, `internal/component/bgp/plugins/rib/README.md`, rows 5, 12, 15) | Verified in `git show e78b5dc8b7`: `bgp-adj-rib-in` row names `ConfigReads` `policy` and `cli:request bgp rib query-selected`; `ribinspect`, `attrmatch`, and `aspathmatch` listed accurately | Yes |
| Source anchors and non-applicable categories (rows 1-3, 6-11, 13-14, 16) | `./bin/le-show-rib/le doc check all` validated all source anchors, 574 YANG/handler contracts, and 3189 digest anchors; `git grep 'show bgp rib'` returns 0 hits in `adj_rib_in`, `reactor`, and `rib-storage-design.md` | Yes |
