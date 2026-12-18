# Spec: show-rib-13-bgp-tooling-senders

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | Rationalising the CLI command tree (one command per subject, old spellings deleted, such as the unified `show rib`) is release work filed under `plan/release/`: the commands that ship in the first release are the ones Ze then supports, so the tree is settled before it ships (`ai/META-DECISIONS-SITUATIONAL.md`, "Release scope and spec planning"; Thomas 2026-12-14, transcribed: "This work is a rationalisation before release so that we can make sure it is all support the cli once released") |
| RFC gaps | - |
| Depends | `spec-show-rib-1-command-providers` (provider registry, `show rib <p>` sugar, the leftover-word refusal), `spec-show-rib-2-plugin-declaration` (provider dispatch, canonical-line authorization), `spec-show-rib-3-sysrib` (`show rib`, `show rib rpf`, the shared keys and views, envelope rules E-1..E-5). Lands in one implementation commit with `spec-show-rib-4-bgp-commands` (the `bgp` provider, the deletion of `show bgp rib`, `show bgp rib rpf` and `\| sent`), `spec-show-rib-5-bgp-rib` (the rows), `spec-show-rib-6-bmp` (the `bmp` provider), `spec-show-rib-11-bgp-received`, `spec-show-rib-12-bgp-product-senders` and `spec-show-rib-14-bgp-example-rename` (A-1). Not `spec-cli-retired-command-hint`: Thomas (2026-12-14, transcribed): "spec-cli-retired-command-hint is post release ATM we do not need this feaure for the rib move" |
| Phase | 3 of 3 (closure ready) |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Split from | `spec-show-rib-every-protocol` |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 13 of the `show-rib` spec set, whose umbrella is `plan/release/features/spec-show-rib-0-umbrella.md`; the set splits `spec-show-rib-every-protocol`, whose design Thomas approved on 2026-12-13. The main session split it off child 4 (`spec-show-rib-4-bgp-commands`) on 2026-12-15, because one spec could not carry the reading every sender directory of `show bgp rib` owes. Child 4 deletes `show bgp rib`, `show bgp rib rpf` and the `| sent` view; this child converts, in the same implementation commit, every development-tooling and test-harness sender of those spellings: the BGP interop checkers (`internal/le/interoplab/bgp`), the test fixtures and plugin drivers (`internal/test/fixture`, with the BMP fixture driver that child 6's D-5 assigns here), the chaos state checker, the terminal-demo validators and scenarios, the site's lab instructions and their browser test, the `le` dispatch selftest, and the example lines in the tests of `le/cli/catalog`, `le/doc/yangcontract`, `le/site`, `test/runner` and `test/mock/tacacs`, with the Stage 1 send grants of the test plugins that dispatch them. The spelling follows the route a line takes (D-1). A line a plugin or an in-process harness dispatches (the fixtures, the RPKI observer, the BMP fixture driver, the chaos check) types the canonical `show rib | limit protocol <p> ...`, and its plugin holds the one narrow grant `cli:show rib | limit protocol <p>`, the prefix of both the line it types and the line the dispatcher reads (D-4). A line typed into the CLI as an operator would type it (the interop checkers' `ze cli -c`, the demos, the site lab) keeps the operator's sugar `show rib bgp ...`. Either way every `| limit` comes before every view, and a view is reached only through the pipe (`show rib bgp | received`, never `show rib bgp received`). Bare `show rib bgp` answers BGP's received routes (child 4 AC-1, the approved design), while bare `show bgp rib` over the whole table answers `sent-received` today, so a sender that relied on that default names its scope to keep its answer. The rows these senders read are reshaped by child 5 (its AC-9) and, for the Adj-RIB-In and pre-policy views, by child 11 (its AC-14), which convert their readers; this child converts what each sender sends and names. Two rulings since the approval bind it. Ruling 2 (no backward compatibility, `docs/architecture/api/commands.md` Design decisions row of 2026-12-13, and Thomas 2026-12-14, transcribed, as quoted in Depends): no sender keeps, translates or names a deleted spelling. Ruling 3 (Ze has no users, `ai/META-DECISIONS.md` "Ze is pre-release", Thomas 2026-12-14: "ZE IS NOT IN PRODUCTION ... THERE IS NO USERS TO WORRY ABOUT"): no authorization-profile migration is owed.

| Sender | Sends or names today | After this child |
|--------|----------------------|------------------|
| Interop checker reading BGP's whole table (`zeShowBGPRIB`) | `show bgp rib` (no scope: `sent-received`) | `show rib bgp \| sent-received` |
| Interop checker: received rows with a narrowing | `show bgp rib \| received \| limit exact <p>` | `show rib bgp \| limit exact <p> \| received` |
| Fixture: received rows with a narrowing | `show bgp rib \| received \| limit exact <p>` | `show rib \| limit protocol bgp \| limit exact <p> \| received` |
| Interop checker: routes sent to a peer | `show bgp rib \| sent` [`\| count`] | `show rib bgp \| advertised` [`\| count`] |
| Fixture: routes sent to a peer | `show bgp rib \| sent` [`\| count`] | `show rib \| limit protocol bgp \| advertised` [`\| count`] |
| Interop checker: counters | `show bgp rib \| status`, `show bgp rib status` | `show rib bgp \| status` |
| Fixture, chaos: counters | `show bgp rib \| status`, `show bgp rib status` | `show rib \| limit protocol bgp \| status` |
| Fixture: RPF lookup | `show bgp rib rpf family <f> address <a>` | `show rib rpf family <f> address <a>` |
| BMP fixture driver | `show bgp rib \| limit protocol bmp \| limit peer <key>` | `show rib \| limit protocol bmp \| limit peer <key>` |
| Test plugin send grants | `cli:show bgp rib` | `cli:show rib \| limit protocol bgp` (and `cli:show rib rpf`, `cli:show rib \| limit protocol bmp` where those lines are sent) |
| Demo validators, site lab steps | `show bgp rib \| best`, `show bgp rib \| received`, `show bgp rib \| advertised` | `show rib bgp \| best`, `\| received`, `\| advertised` |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`.
  -> Constraint: a plugin can run in another process; every fixture and checker reaches BGP and BMP only through the dispatcher by a text line, never a Go call into a plugin package.
  -> Constraint: shipped `ze` never links `internal/le` or `internal/test/fixture`; nothing here changes that.
- [ ] `internal/le/README.md`, `docs/architecture/le-tooling.md` (primary design document of every `internal/le` directory here).
  -> Constraint: run one package through `./le test unit pkg path <dir>/`, never a bare `go test`.
- [ ] `internal/test/README.md`, `docs/architecture/testing/runner-architecture.md` (primary design document of `fixture`, `runner`, `mock/tacacs`).
  -> Constraint: a fixture runs the `ze` and `le` the run built; an uncommitted fixture edit runs only through `./le test functional <suite>` or a named build.
- [ ] `internal/chaos/README.md`, `docs/architecture/chaos-web-dashboard.md` (primary design document of `chaos/inprocess`), "In-Process Wire Faults, Online StateChecker".
  -> Constraint: the `StateChecker` asserts live `bgp-rib` status at settle.
- [ ] `docs/architecture/api/commands.md`, Design decisions.
  -> Constraint: `| limit` is pre-processing before an answer-replacing view (2026-12-12).
  -> Constraint: no backward compatibility to earlier command spellings (2026-12-13).
- [ ] `plan/release/features/spec-show-rib-4-bgp-commands.md` - D-3 (code senders send the canonical `show rib | limit protocol bgp ...`; operator lines and tests show `show rib bgp ...`), the `bgp` provider's keys and views (AC-2, AC-3), bare `show rib bgp` answering received routes (AC-1), a view word after `show rib bgp` refused with the pipe fix (AC-6), the deletion of `| sent` (AC-4), AC-10 (every `.ci` test, doc page and demo naming `show bgp rib` as a command is child 4's).
- [ ] `plan/release/features/spec-show-rib-5-bgp-rib.md` - AC-9 and its census rows: the row readers in `internal/le/interoplab/bgp` and `internal/test/fixture` are child 5's; BGP route facts move under `attributes` (C-2, Option A, Thomas 2026-12-15).
- [ ] `plan/release/features/spec-show-rib-6-bmp.md` - D-5 (the BMP fixture driver is this child's), the `bmp` provider's `| limit peer`.
- [ ] `plan/release/features/spec-show-rib-11-bgp-received.md` - AC-14: the Adj-RIB-In and pre-policy lines and row readers of `interoplab/bgp` `check_rfc7947_filtered.go`, `check_rpki_reload.go`, `helper.go` and `site/terminaldemo` `validate_rpki.go`, `validate_policy_evidence.go` are child 11's.

**Key insights:**
- The interop checkers hold BGP's lines in two constants (`zeShowBGPRIB`, `zeShowBGPRIBStatus`) and some thirty `zeCommand(...)` literals; the fixtures hold theirs in literals passed to a few poll and dispatch helpers. The conversion is a mapping over those literals, not new logic.
- A plugin's `cli:` send grants are matched twice: by the bus send gate against the line it typed, before any sugar is resolved, and by the dispatcher against the line as read, which child 2 makes canonical. Only a grant that prefixes both passes, so a plugin types the canonical form and holds `cli:show rib | limit protocol <p>`, the prefix of both.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/interoplab/bgp/names.go` - `zeShowBGPRIB` (`show bgp rib`) and `zeShowBGPRIBStatus` (`show bgp rib | status`), sent through `zeCommand` by `checkers.go` and `check_bmp_locrib_pmacct.go`; `git grep -c 'show bgp rib'` finds 35 files in the directory, 103 lines, among them `check_special.go`, `check_srv6_resolvability.go`, `check_extras.go`, `check_fib_depth.go`, `check_gr_retention_bird*.go`, `check_rfc2545_neighbor_flip.go` (`show bgp rib | sent`), `ze_piped_rows.go` and their tests.
- [ ] `internal/le/interoplab/bgp/helper.go` - the RPKI observer plugin declares the Stage 1 sends `cli:show bgp rpki` and `cli:show bgp rib` and dispatches `show bgp rib | adj-rib-in` (that line is child 11's AC-14; the grant is this child's).
- [ ] `internal/le/interoplab/bgp/check_gr_retention_bird_test.go` - `projectGRRetentionPeerDetail` maps the recorded argvs of the committed lab recording `testdata/bgp-gr-retention-bird/*.jsonl` (2026-12-03) onto the converted ones, "leaving the checked-in recording ... unchanged"; the recording holds three `show bgp rib status` and three `show bgp rib | received` queries (`--format json`), and the projection maps only the first.
- [ ] `internal/component/bgp/plugins/rib/rib_pipeline.go` - `parsePipelineOperations`: with no scope operation the scope is `sent-received` over the whole table (`wholeTableRead`); a lookup walk (`exact`, `covering`, `longest-match`) makes it `received`; `| limit prefix` is no lookup walk but a value filter (`buildValueFilterStage`), which leaves the whole-table read, so a no-scope line carrying it reads `sent-received`; `| limit community-list` or `as-path-list` (`inspection`), or `| recursive` or `| depth` of 2 or more over a lookup walk, makes it `candidates`. `| status`, `| summary` and `| best` are answered before the scope is read (`statusViewAt`, `bestPipeline`).
- [ ] `internal/test/fixture/plugin_fixture_04_bmp.go` - `bmpIngestStreams04` and `bmpIngestTwoOctet04` poll `show bgp rib | limit protocol bmp | limit peer <key>` for each stream key `show bmp | peers` lists and read the answer by `containsPrefix04` (the prefix anywhere in the encoded answer) or by the encoded bytes (the AS path 65002 65003); `bmpIngest04` reads `show bmp | rib` by `containsPrefix04`, and `hasRoute04` finds a `prefix` key anywhere.
- [ ] `internal/test/fixture/plugin_narrow_grant_corpus.go` - `redistExplicitSourceGrantDriver` declares the Stage 1 sends `cli:show bgp rib`, `busMsgShowBGP` (`cli:show bgp`) and `busMsgShowEventDelivery`; `plugin_fixture_06.go` (`plugin/fib-recursive`) also declares `cli:show bgp rib`, and `cli:show bgp` covers every `show bgp rib` line by word prefix today.
- [ ] `internal/component/plugin/server/dispatch.go` - a plugin's dispatched line meets two checks, both built from its `cli:` grants. First, `dispatchCommandPeerResponse` passes `cli:` plus the typed line with its whitespace normalized (`normalizeBusCommandPath`) to the bus send gate (`checkEngineOpBusSend` in `bus_op_gate.go`), which matches it against each declared grant by word prefix (`cliPrefixMatches` in `bus_filter.go`). Second, it dispatches under the plugin's identity (`internalPluginIdentity`), and the dispatcher authorizes the line as read (`dispatchLine` -> `isAuthorized` in `command.go` -> `authorizePluginIdentity` in `internal/component/authz`), matching its tokens joined by single spaces against the prefixes of the profile compiled from the same filter (`compiledFilterToCommandProfile`, from `AllowedCLIPrefixes`), by word prefix as well, and it runs even with no operator authorization configured (`authorizeWithNilStore`). Child 2 makes the line as read the canonical `show rib | limit protocol <p> ...`, so a grant on the sugar (`cli:show rib bgp`) passes the first check and fails the second. A grant holding `|` passes both: a `cli:` message name refuses only control bytes and surrounding spaces (`validMessagePartName`), both matchers compare plain text at a space boundary, and the pipe token is joined unquoted (`aaa.CanonicalCommand` quotes only a token holding a space, a quote or a backslash).
- [ ] `internal/test/fixture` - 78 files, 351 lines name `show bgp rib` (`git grep -c`): positional views (`show bgp rib status`, `show bgp rib received`), `| limit` after a view, `| sent`, `show bgp rib rpf family <f> address <a>` (`plugin_fixture_03_fastpath_replay.go`, `plugin_fixture_14.go`), the shapes tables of `ui_fixture_show_bgp_declared_shapes.go` and `ui_fixture_show_bgp_plugin_shapes.go`, and `plugin_fixture_command_catalog.go`, which asserts that `bgp-rib` declares `show bgp rib` and child `show bgp rib rpf` with an answer shape, column order, address fields and pipe operations.
- [ ] `internal/chaos/inprocess/state_checker.go` - `CheckLiveRIB` executes `show bgp rib | status` through the reactor's `ExecuteCommand`, which dispatches with no plugin identity (no grant governs the line), and reads `running`, `routes-in`, `routes-out`; its violation texts name the line.
- [ ] `internal/le/site/homebody.go` - the home page lab steps tell the reader to run `show bgp rib | received` and `show bgp rib | advertised`, and the terminal example runs `ze cli ... -c "show bgp rib | received"`; `internal/le/site/browsertest/router_lab_test.go` types and asserts those lines.
- [ ] `internal/le/cli/dispatch/selftest.go` - `liveCommands` lists `show bgp rib` among "spelling[s] the verb-first tree declares today".
- [ ] `internal/le/doc/yangcontract/usage.go` - the `usageMarkers` comment quotes the `bgp rib` RPCs as writing "Syntax: show bgp rib [scope] [filters...]", which no YANG text holds today.
- [ ] `internal/le/test/integration/stress.go` - the `stressReach.queryURL` comment says the Looking Glass serves the query from `show bgp rib | best`.
- [ ] `internal/le/site/terminaldemo` - `validate_runtime.go` reads `show bgp rib | best | no-more` after a `request bgp rib inject`; `scenarios_routing.go` reads `show bgp rib | adj-rib-in | json | no-more` twice; `validate_rpki.go` and `validate_policy_evidence.go` hold child 11's lines.
- [ ] `internal/le/site/testdata` - `published-*` files cut from what gh-pages 2fa8fa2ad published (`commands_test.go`, `config_test.go`, `authored_test.go`): the renderer tests prove the renderer reproduces that publication, which listed `show bgp rib`, `show bgp rib best`, `show bgp rib best status`, `show bgp rib rpf`, `show bgp rib status` (paths no command declares today).
- [ ] `internal/le/spec/design/testdata/incident-pipe-chain.md` - the archived spec text of commit 2616478e64, replayed verbatim by `incident_test.go`.
- [ ] `internal/le/cli/catalog/render_test.go`, `internal/le/doc/yangcontract/command_surfaces_test.go`, `internal/le/site/catalogfields_test.go` - synthetic fixes `ze show bgp rib | count`, `ze show bgp rib status`, `ze show bgp rib status | count`.
- [ ] `internal/test/runner/netns_child_test.go`, `internal/test/mock/tacacs/acct_command_test.go` - argv and accounting literals `show bgp rib`, `show bgp rib | count`.

**Behavior to preserve:**
- Every interop checker, fixture, chaos check and demo validator asserts what it asserts today, on the routes and counts it reads today.
- Every test plugin is authorized for exactly the lines it sends, no wider than today.
- The committed lab recording, the site's capture of the 2fa8fa2ad publication and the archived incident spec stay byte for byte.

**Behavior to change:**
- A line a plugin or an in-process harness dispatches names `show rib | limit protocol bgp ...`, `show rib | limit protocol bmp ...` or `show rib rpf ...`; a line typed into the CLI names `show rib bgp ...` or `show rib rpf ...` (D-1); every `| limit` before every view, a view never as a word.
- A plugin that sent `show bgp rib` holds `cli:show rib | limit protocol <p>` in place of its `show bgp rib` grant (D-4).
- A line that relied on the whole-table default names `| sent-received`, one that relied on the inspection default names `| candidates` (D-2).
- `| sent` becomes `| advertised`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Interop command constants and `zeCommand` | `internal/le/interoplab/bgp/names.go` `zeShowBGPRIB`, `zeShowBGPRIBStatus`; `zeCommand` | Build the `ze cli` argv each checker runs in the Ze container | Converted: the constants and literals take the mapping of D-1 and D-2; no second builder is added |
| Recorded-run replay with argv projection | `internal/le/interoplab/bgp/check_gr_retention_bird_test.go` `projectGRRetentionPeerDetail` | Maps recorded pre-migration argvs and answers onto the converted ones, leaving the recording unchanged | Extended: it also maps the recorded `show bgp rib \| received` query, and keeps mapping `show bgp rib status`, onto the converted lines (D-3, AC-9) |
| Fixture poll and dispatch helpers | `internal/test/fixture` `pollCommand04`, `plugin14PollCommand`, `plugin14Dispatch`, `plugin16Dispatch`, `done03` and their peers | Dispatch a line through the SDK and poll until a predicate holds | Not changed: only the lines they are handed change |
| Stage 1 bus send grants and the two checks built from them | SDK `Registration.Sends`; the bus send gate `checkEngineOpBusSend` (`dispatchCommandPeerResponse`, `cliPrefixMatches`); the dispatcher's authorization `dispatchLine` -> `isAuthorized` -> `authorizePluginIdentity` over `compiledFilterToCommandProfile`, also under `authorizeWithNilStore` | Authorize a plugin's dispatched line twice, each by word prefix: the typed line against the declared grants, and the line as read against the profile compiled from the same grants | Used unchanged: a plugin types the canonical form and holds `cli:show rib \| limit protocol <p>`, which prefixes both (D-4, AC-6, AC-12) |
| Child 11's Adj-RIB-In conversion | `spec-show-rib-11-bgp-received` AC-14 | Converts the Adj-RIB-In and pre-policy lines and row readers in five tooling files | Does not apply here: those lines are child 11's (D-5) |
| Child 5's row-reader conversion | `spec-show-rib-5-bgp-rib` AC-9 | Converts the readers of `best-path`, `best-peer` and the BGP row keys in `interoplab/bgp` and `fixture` | Does not apply to the readers: this child converts no reader of a live answer. One exception, named in D-5: AC-9's test projection reshapes the answers the lab recording holds into the row shape child 5 gives them, so the replayed checker, which child 5 converts, reads that shape |
| Child 4's conversion of `.ci` tests, pages and demos | `spec-show-rib-4-bgp-commands` AC-10 | Converts every `.ci` test, doc page and demo naming `show bgp rib` as a command | Does not apply here: this child edits no `.ci` text; the `.ci` tests that run its fixtures are its proof (D-5) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Code that only works internal is broken." | agrees | Every fixture and checker reaches BGP and BMP through the dispatcher by a text line, internal or forked, as today |
| `ai/doors/system.md` | The core knows nothing, and everything registers | the door every change reads | "Shipped `ze` never links `internal/le` or `internal/test/fixture/...`." | agrees | No import changes; only line literals, grants and comments |
| `docs/architecture/le-tooling.md` | Design decisions | primary design document of every `internal/le` directory here | "For Codex CLI, use the in-process adapter and verified reads" | agrees | No hook change |
| `docs/architecture/testing/interop.md` | Design decisions | derived (`interoplab/bgp`, `test/fixture`) | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No kernel capability change; only checker lines |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | No api-flow comparison change |
| `docs/architecture/testing/interop.md` | Design decisions | derived | "Repair the scoped VPN helper startup race in spec #4" | agrees | No VPN helper change |
| `docs/architecture/route-selection.md` | Design decisions | derived (`interoplab/bgp`, `test/fixture`) | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block" | agrees | No next-hop resolution change |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | derived (`interoplab/bgp`) | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | No refusal accounting change |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | derived (`test/fixture`) | "The RIB owes no order between different prefixes it sends together" | agrees | No converted line adds a wire-order assertion; each test keeps the assertions it holds |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived (`test/fixture`) | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Each test plugin's Stage 1 grant names the message it now sends, `cli:show rib \| limit protocol <p>` for the canonical line it types. The profile compiled from its filter, as today, holds the same prefix, so the grant authorizes both the typed line the bus send gate judges and the line as read that the dispatcher authorizes against that profile; no plugin identity is authorized by any other route (D-4, AC-6, AC-12) |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | No boot failure change |
| `docs/architecture/api/process-protocol.md` | Design decisions | derived | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No AS_SET grant change |
| `docs/architecture/resolve.md` | Design decisions | derived (`test/fixture`) | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver change |
| `docs/features/dns-resolver.md` | Design decisions | derived (`test/fixture`) | "Ze itself never reads or uses `resolv.conf` on any platform" | agrees | No resolver change |
| `docs/architecture/web-interface.md` | Design decisions | derived (`test/fixture`, `le/site`) | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No start or auth-mode change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Login form + session cookie (matching the web UI)" | agrees | No login change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Gate the JSON API under the same per-user authentication as HTML pages" | agrees | No authentication change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | No Looking Glass dispatch changes here (child 12); the fixtures that drive it keep their identities |
| `docs/architecture/web-interface.md` | Design decisions | derived | "A browser that presents no credential to the web UI" | agrees | No login redirect change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth mode change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The looking glass is a public service that needs neither TLS nor authentication" | agrees | No transport change |
| `docs/architecture/web-interface.md` | Design decisions | derived | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No transport change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived (`test/fixture`) | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No listener change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "The web and looking glass use the shared `listenerTLSMaterial` precedence" | agrees | No certificate change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "A certificate that cannot be presented never stops ze from starting" | agrees | No start change |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | derived | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener" | agrees | No RFC 8522 transport change |
| `docs/architecture/api/architecture.md` | Design decisions | derived (`test/fixture`) | "keeps the line intact and places an inline `# implied: ...` comment" | agrees | No config display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Everything on the bus is a participant named by its configuration path" | agrees | The test plugins stay participants that register what they send; only the message name of a converted send changes |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `send > to` list written on a participant replaces the destinations" | agrees | No destination change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A `receive > from` list limits who may address a participant" | agrees | No receive list change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "A send and a receive allow-list of message names" | agrees | No configured allow-list governs a converted line: the two `.ci` lists naming `cli:show bgp` govern fixtures that send no `show bgp rib` line (census); the declared grants are converted (AC-6) |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "What is written on the participant and what is written in the `bus` section compile into one filter per participant" | agrees | No filter compilation change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The bus does not arbitrate between participants" | agrees | No bus change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "One display shows every registered default beside what the operator wrote" | agrees | No bus display change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No route distribution change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An origin NLRI that carries an explicit `path-information`" | agrees | No rail selection change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "The dissemination role graph is compiled once per input generation" | agrees | No role graph change |
| `docs/architecture/api/architecture.md` | Design decisions | derived | "An API config session (REST, gRPC, gNMI) commits its recorded changes" | agrees | No config session change |
| `docs/architecture/api/commands.md` | Design decisions | derived (`test/fixture`, `le/cli/catalog`, `le/doc/yangcontract`) | "The pipe wins: a command path names the subject and stops" | agrees | Every converted line names the subject `show rib` with its protocol word, and its scope, views and terminals as pipes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it" | agrees | No pipe operation changes |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed" | agrees | No graceful-restart change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | No peer read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | No interface command |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No shell command change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Each operational subject owns one rich, logically nested data tree" | agrees | The tooling reads BGP's table through the one routing-table subject `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`\| status` and `\| summary` are standard pipe commands across subjects" | agrees | The counters are read with the `\| status` pipe (`show rib bgp \| status`), never a path word |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | No renderer change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze" | agrees | The tooling reads lists of rows as today |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | No peer-row field read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Uniform route payload shape and pipe lookup" | agrees | This child writes no product row and converts no reader of a live answer; the row reshaping and its departure from this row are child 5's (its C-2, Option A, Thomas 2026-12-15). The one place this child touches a row is the exception D-5 names: AC-9's test projection reshapes the answers the lab recording holds into child 5's departing shape, so the replayed checker reads what a live run now answers; the projection makes no product row and departs from nothing child 5 has not |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command that has `\| limit` keys declares one default selector" | agrees | The converted lines send no positional value: every value is on a `\| limit` pipe |
| `docs/architecture/api/commands.md` | Design decisions | derived | "When the one word typed after a command names a view that command registers" | agrees | A line that typed a view as a word (`show bgp rib status`, `show bgp rib received`) is converted to the pipe form, the canonical spelling; after `show rib bgp` a view is reached only through the pipe (child 4 AC-6) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A word left over after a command's declared grammar" | agrees | No converted line carries a leftover word |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Every value the tooling sends is judged by the provider key's type before dispatch |
| `docs/architecture/api/commands.md` | Design decisions | derived | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | The tooling sends registered family names (`ipv4/unicast`) to `\| limit family`, never a short form |
| `docs/architecture/api/commands.md` | Design decisions | derived | "Before the first release Ze owes no backward compatibility to its own earlier command spellings" | agrees | No sender keeps or translates `show bgp rib` or `\| sent`; the only texts left naming them are records (the lab recording, the 2fa8fa2ad capture, the archived spec, D-3), which are no help, documentation or message |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | No registration here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A configured object whose name is the word of a child command" | agrees | No warning change |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | The tooling sends `exact`, `covering`, `longest-match` and `prefix` as `\| limit` pipes, never as a word |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`\| limit` is pre-processing" | agrees | Every converted line puts every `\| limit` before its scope, view and terminal (D-1) |
| `docs/architecture/api/commands.md` | Design decisions | derived | "The BGP peers are their own subject, `show bgp peer`" | agrees | No peer read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp peer` answers the peer rows themselves" | agrees | No peer read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "`show bgp \| summary` answers the BGP summary" | agrees | No summary read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | No summary read changes here |
| `docs/architecture/api/commands.md` | Design decisions | derived | "A transition row of `show bgp peer \| history` names the configured peer in `name`" | agrees | No history read changes here |
| `docs/architecture/core-design.md` | Design decisions | derived | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane verdict change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall verifier change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every data-plane selector names the plane it programs" | agrees | No selector change |
| `docs/architecture/core-design.md` | Design decisions | derived | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No egress change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Within an export chain, explicit next-hop sets" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No chain change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No start behavior change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | No boot change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | No mandatory-entry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "ze keeps only the management plane running" | agrees | No boot-failure change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Keep existing plugin failure handling" | agrees | No failure-handling change |
| `docs/architecture/core-design.md` | Design decisions | derived | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers" | agrees | No peer reporting change |
| `docs/architecture/core-design.md` | Design decisions | derived | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No neighbour retry change |
| `docs/architecture/core-design.md` | Design decisions | derived | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | No firewall term change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | No arbitration change |
| `docs/architecture/core-design.md` | Design decisions | derived | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | No profile change; the converted lines are read commands, judged on the canonical line (child 2) |
| `docs/architecture/core-design.md` | Design decisions | derived | "A BGP prefix-list entry may name an address group" | agrees | No prefix-list change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived (`test/fixture`) | "Start interfaces first, then configured SSH independently of BGP" | agrees | No start order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start eligible routing protocols in ascending order of configured `rib distance`." | agrees | No start order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Start configured SSH without waiting for VPP firewall programming." | agrees | No SSH change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Stagger eligible routing protocol starts by one second" | agrees | No start timing change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "The three ordering decisions of 2026-12-13 govern configuration apply order" | agrees | No apply order change |
| `docs/architecture/hub-architecture.md` | Design decisions | derived | "Order BGP in the routing configuration apply sequence by `rib distance ebgp`" | agrees | No apply order change |
| `docs/architecture/fleet-config.md` | Design decisions | derived (`test/fixture`) | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | No fleet listener change |
| `docs/architecture/fleet-config.md` | Design decisions | derived | "Allow first provisioning and later edits from the device" | agrees | No fleet editing change |
| `docs/architecture/fleet-alarms.md` | Design decisions | derived (`test/fixture`) | "For a declared device that has never connected" | agrees | No alarm change |
| `docs/architecture/vpp-host-tuning.md` | Design decisions | derived (`test/fixture`) | "When Ze does not believe the host has enough resources for VPP to remain stable" | agrees | No VPP change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived (`test/fixture`) | "Static policy groups hold values without per-entry expiry" | agrees | No group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "All firewall tables referencing a dynamic policy group share its learned addresses" | agrees | No dynamic group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Refresh the shared expiry of a learned address on each successful insertion" | agrees | No dynamic group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "restrict each `dynamic` address group to at most one firewall table" | agrees | No dynamic group change |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | derived | "Preserve learned `dynamic` group entries and remaining timeouts across unrelated firewall reloads" | agrees | No reload change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived (`test/fixture`) | "Replace `firewall domain-group` with an address group" | agrees | No address group change |
| `docs/architecture/address-group-owner.md` | Design decisions | derived | "Move the bounded change log for sourced address groups" | agrees | No change log change |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | derived (`test/fixture`) | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | No validation change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived (`test/fixture`) | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | No refresh change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No ExaBGP format change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No ExaBGP endpoint change |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "The routes of a migrated ExaBGP script skip the RIB" | agrees | No RIB distribution change; a fixture reading such routes keeps the scope it read (AC-2) |
| `docs/architecture/exabgp-bridge.md` | Design decisions | derived | "ExaBGP wrapper endpoints request `base64`" | agrees | No transport change |
| `docs/architecture/meta/role.md` | Design decisions | derived (`test/fixture`) | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | No OTC change |
| `docs/architecture/storage-backends.md` | Design decisions | derived (`test/fixture`) | "Configuration restore uses the active saved filter records in an existing backup." | agrees | No restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | No restore change |
| `docs/architecture/storage-backends.md` | Design decisions | derived | "Keep the BGP graceful-restart marker beside the database" | agrees | No marker change |
| `docs/guide/graceful-restart.md` | Design decisions | derived (`test/fixture`) | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers" | agrees | No GR config change |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Preserve LLGR_STALE on every further advertisement" | agrees | No LLGR change; a fixture reading stale routes keeps the scope it read (AC-2) |
| `docs/guide/graceful-restart.md` | Design decisions | derived | "Toward an IBGP neighbour without LLGR whose `send-community` suppresses standard communities" | agrees | No LLGR change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived (`test/fixture`) | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | No dampening |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | No re-advertisement change |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | derived | "A peer's link scope is published by the watch fan-out" | agrees | No link scope change |
| `docs/architecture/update-building.md` | Design decisions | derived (`test/fixture`) | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | No encoding change |
| `docs/architecture/update-building.md` | Design decisions | derived | "A condition-flip rebuild of a direct row (`refeed-local`)" | agrees | No rebuild change |
| `docs/architecture/config/syntax.md` | Design decisions | derived (`test/fixture`) | "The short form at the edge of the tree is a screen display only." | agrees | No config display change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No config display change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A validation hint whose line is the line that opens a context" | agrees | No editor change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "A deactivated list entry never shares its key with another entry of the same list." | agrees | No config change |
| `docs/architecture/config/syntax.md` | Design decisions | derived | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | No editor change |
| `docs/contributing/running-commands.md` | Design decisions | derived (`le/*`) | "Every Go command le starts, a test run included, keeps its temp dirs in one directory" | agrees | No temp directory change |
| `docs/contributing/running-commands.md` | Design decisions | derived | "The age floor below which the store trim and `./le scratch clean` never remove a build cache entry" | agrees | No cache change |
| `docs/architecture/config/system-update.md` | Design decisions | derived (`test/fixture`) | "A Ze release is named YY.WW.DR" | agrees | No release naming change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived (`test/fixture`) | "is resolved by the VPP lifecycle rules" | agrees | No VPP or PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "read back by exact identity over the new connection of the same pidfd-proven process" | agrees | No VPP or PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "a reconnect to the same pidfd-proven process whose full readback matches (option C) keeps the sessions" | agrees | No VPP or PPPoE change |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | derived | "resolves on the VPP lifecycle's two recovery forms" | agrees | No VPP or PPPoE change |
| `docs/architecture/appliance/self-update.md` | Design decisions | derived (`test/fixture`) | "The automatic update is for Linux only." | agrees | No update change |
| `docs/architecture/cli/command-completion.md` | Design decisions | derived (`test/fixture`) | "key that declares a value check completes its value from that declaration" | agrees | No completer change; a fixture that completes a `\| limit family` value on BGP's table types it on `show rib bgp` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "we should use/store the hash of the yang we pre-compiled" | agrees | No YANG change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A fresh download generates the built-in YANG cache on its first build" | agrees | No YANG change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The interactive CLI and config editor follow shell key conventions" | agrees | No editor change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The settings a client gives feature X" | agrees | No YANG node change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | No BFD change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | No session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The adoption offer is by identity (account and origin)" | agrees | No session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Adopting requires the `config set` permission" | agrees | No session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | No session change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The config editor's session verbs are verb first" | agrees | No session verb change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The allow and deny source lists of a service are checked by the service itself" | agrees | No source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | No WireGuard change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes" | agrees | No address-matching leaf change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | No firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "One keyword, `none`, may stand alone in any address list" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A deny, drop or reject rule whose own address list is the literal `[ none ]` is accepted" | agrees | No firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "is superseded where it refuses a blocking rule naming a group that holds `none`" | agrees | No firewall rule change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Every named definition a config references by `@name` lives under `policy`" | agrees | No named definition change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group names each source of its members by the form of its entries" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A list may name a defined empty group alongside other members" | agrees | No address list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | No group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A nonempty group with no address of the table" | agrees | No firewall table change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "The longest matching prefix wins across service `allow-from` and `deny-from`" | agrees | No source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Equal-length matches on both service lists deny access" | agrees | No source-list change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "A management access change that would lock out the committing session" | agrees | No commit change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Protect the entire `policy` root against data-plane pruning at startup" | agrees | No startup pruning change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Investigate chained set lookups and XFRM marks" | agrees | No IPsec change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group has at most one membership source" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "An address group `url` accepts HTTP and HTTPS without a scheme warning" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "Use the group-level `invert yes` modifier for the complement of membership" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | No address group change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | derived | "refuse `invert yes` on `dynamic` address groups at commit" | agrees | No address group change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived (`test/fixture`) | "Credit what ships" | agrees | No credit change; nothing here ships |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Each credit carries name, version, licence, copyright holder and the why sentence" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The curated list stays `website/data/dependencies.json`" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The appliance image's own contents are a spec of their own" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The router's web interface gets no dedicated page" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The commands are spelled `ze thanks` and `ze thanks licence`" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The traffic-usage plugin is Ze's own code" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "The root certificate data inside `golang.org/x/crypto/x509roots/fallback`" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "Where upstream does not state all of a licence" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "What the licence is matters more than who holds the copyright" | agrees | No credit change |
| `docs/architecture/third-party-credits.md` | Design decisions | derived | "`NOTICE` carries no per-work attribution" | agrees | No credit change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived (`test/fixture`) | "The proposed alarm defaults apply together." | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "Thomas chose the following rule for Resource high at reconnect." | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "When a critical alarm becomes visible again after its cause clears" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "For Force complete on a staged rollout" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "The post-release device page offers the same authorized alarm rows" | agrees | No fleet change |
| `docs/architecture/fleet-interface.md` | Design decisions | derived | "Do not build the fleet interface in ze by default" | agrees | No build tag change |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived (`le/*`) | "The token-position rule for operational commands stays unchanged." | agrees | The tooling types no value after a subcommand: every value is on a pipe |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | derived | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | No configuration path change |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An interop scenario's checker running `ze cli -c "<line>"` in the Ze container; a test plugin's `DispatchCommand`; the chaos harness's `ExecuteCommand`; a demo validator's CLI call; a reader following the site's lab steps.

### Transformation Path
1. **Line.** A plugin or in-process sender writes `show rib | limit protocol <p>` (or `show rib rpf`); a CLI sender writes the sugar `show rib bgp` (or `show rib rpf`); then the `| limit` operations, the scope or view, then the terminal (D-1).
2. **Bus send gate, for a plugin sender.** The engine matches `cli:` plus the typed line, whitespace normalized, against the plugin's Stage 1 grants by word prefix (`dispatchCommandPeerResponse` -> `checkEngineOpBusSend`); `cli:show rib | limit protocol <p>` covers the canonical line.
3. **Dispatch and authorization of the line as read.** The dispatcher resolves the sugar of a CLI line to `show rib | limit protocol <p>` (child 1; a canonical line has none to resolve), authorizes the canonical line (child 2) under the caller's identity, for a plugin against the profile compiled from its grants (`dispatchLine` -> `isAuthorized` -> `authorizePluginIdentity`, `compiledFilterToCommandProfile`), and reaches the provider (children 4, 6) or `sysrib` (child 3).
4. **Answer.** The sender reads the D-3 envelope through the readers children 5 and 11 convert.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Test plugin -> engine dispatcher | SDK `DispatchCommand`, judged by the bus send gate on the typed line and by the dispatcher on the line as read, both against the plugin's send grants | Yes (AC-6, AC-12: `redistExplicitSourceGrantServes`, `test/plugin/redistribute-explicit-attach-kept.ci`) |
| Interop checker -> Ze container CLI | `ze cli -c` | Yes (Docker real-daemon interop on `claude` at `8ddfc7d5e3`: `bgp-srv6-resolvability-frr`, `bgp-ecmp-frr`, `bgp-cluster-list-length-bird`) |

### Changed-Wire Census

**Search evidence:** `git grep -n 'show bgp rib'`, `git grep -n 'show-bgp-rib'`, `git grep -n 'cli:show bgp'` and `git grep -n 'limit protocol bmp'` over `internal/le`, `internal/test`, `internal/chaos` on 2026-12-15, plus `git grep -n 'show bgp$'` for a line split before `rib` (positive controls: `internal/le/interoplab/bgp/names.go` `zeShowBGPRIB`, `internal/test/fixture/plugin_fixture_04_bmp.go` `bmpIngestStreams04`, `internal/chaos/inprocess/state_checker.go` `CheckLiveRIB`). Counts: `interoplab/bgp` 35 files (103 lines) and one recording, `test/fixture` 78 files (351 lines), `le/site` 2 files and 5 captures, `le/site/terminaldemo` 5, `le/site/browsertest` 1, `le/cli/catalog` 1, `le/cli/dispatch` 1, `le/doc/yangcontract` 1 and the `usage.go` comment, `le/test/integration` 1, `le/spec/design/testdata` 1 archive, `test/runner` 1, `test/mock/tacacs` 1, `chaos/inprocess` 1.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Interop checker lines | writer | `internal/le/interoplab/bgp` `names.go` constants, the `zeCommand(...)` literals of `checkers.go`, `check_*.go`, `register_*.go`, `ze_piped_rows.go` | Dispatched argv | Converted by D-1 and D-2 (AC-1, AC-2), except child 11's AC-14 lines |
| Interop checker lines | reader | Ze in the scenario container (the `bgp` provider, child 4); the checkers' unit tests asserting the argv | Expected argv | The provider answers them; the tests converted (AC-1) |
| Recorded lab argvs | writer | The lab run of 2026-12-03 captured in `internal/le/interoplab/bgp/testdata/bgp-gr-retention-bird/*.jsonl` | Three `show bgp rib status` and three `show bgp rib \| received` queries | Preserved: a record of that run (D-3) |
| Recorded lab argvs | reader | `check_gr_retention_bird_test.go` `projectGRRetentionPeerDetail`, then the replayed checker | Recorded argvs matched literally | The projection maps both recorded argvs onto the converted lines (AC-9) |
| Fixture lines | writer | `internal/test/fixture` literals handed to the poll and dispatch helpers; the shapes tables | Dispatched lines | Converted to the canonical form by D-1, with D-2 (AC-3) |
| Fixture lines | reader | The engine dispatcher and the providers; the `.ci` tests that run each fixture (their text is child 4's) | The `.ci` runs | The fixtures pass under the converted `.ci` tests (AC-3) |
| BMP fixture line | writer | `internal/test/fixture/plugin_fixture_04_bmp.go` `bmpIngestStreams04`, `bmpIngestTwoOctet04` | `show bgp rib \| limit protocol bmp \| limit peer <key>` (child 6 D-5) | `show rib \| limit protocol bmp \| limit peer <key>` (AC-4) |
| BMP fixture line | reader | The `bmp` provider through the dispatcher (child 6), answering rows from `bgp-rib` (child 5) | Provider dispatch | Answers the converted line (AC-4) |
| BMP route answer | writer | `bgp-rib`'s rows through the `bmp` provider and through `show bmp \| rib` (children 5, 6) | D-3 envelope | Reshaped by children 5 and 6 |
| BMP route answer | reader | `plugin_fixture_04_bmp.go` `containsPrefix04`, `hasRoute04`, the AS path byte check | The prefix in the encoded answer; a `prefix` key | Preserved: `prefix` is a core key of the D-3 envelope and the AS path stays in the answer under `attributes` (AC-4) |
| `show rib` and `show rib rpf` declarations | writer | `sysrib` (child 3), the `bgp` provider (child 4), `bgp-rib`'s hidden command (child 5) | Declarations in the command registry | Replace the `show bgp rib` and `show bgp rib rpf` declarations `bgp-rib` makes today |
| `show rib` and `show rib rpf` declarations | reader | `internal/test/fixture/plugin_fixture_command_catalog.go` `catalogCommandRibRPF` and its assertions | Asserted declarations | Assert the declarations that now carry each fact (AC-5) |
| Stage 1 send grants | writer | `internal/test/fixture` `plugin_narrow_grant_corpus.go`, `plugin_fixture_06.go`, every fixture relying on `busMsgShowBGP` for a converted line; `internal/le/interoplab/bgp/helper.go` | `cli:show bgp rib`, `cli:show bgp` | `cli:show rib \| limit protocol <p>` (and `cli:show rib rpf`) covers every converted line its plugin sends and names no deleted path (AC-6) |
| Stage 1 send grants | reader | The bus send gate on the typed line (`dispatchCommandPeerResponse`, `checkEngineOpBusSend`, `cliPrefixMatches`); the dispatcher's authorization of the line as read (`authorizePluginIdentity` over `compiledFilterToCommandProfile`) | Word-prefix match of the typed line, and of the canonical line as read | Unchanged; the canonical grant prefixes both, and another protocol's line is refused (AC-6, AC-12) |
| Chaos live-RIB check | writer | `internal/chaos/inprocess/state_checker.go` `CheckLiveRIB` | `show bgp rib \| status` | `show rib \| limit protocol bgp \| status`; the violation texts name it (AC-7) |
| Chaos live-RIB check | reader | The reactor's `ExecuteCommand`, the `bgp` provider and `bgp-rib`'s status answer (children 4, 5) | `running`, `routes-in`, `routes-out` | Answered as today (AC-7) |
| Demo validator and scenario lines | writer | `internal/le/site/terminaldemo` `validate_runtime.go`, `scenarios_routing.go` | `show bgp rib \| best \| no-more`, `show bgp rib \| adj-rib-in \| json \| no-more` | `show rib bgp \| best \| no-more`, `show rib bgp \| adj-rib-in \| json \| no-more` (AC-8) |
| Demo validator and scenario lines | reader | Ze in the demo run, through its CLI; the validators' decoders | The answers they judge | Answer the converted lines (AC-8) |
| Site lab steps | writer | `internal/le/site/homebody.go` | `show bgp rib \| received`, `\| advertised` | `show rib bgp \| received`, `\| advertised` (AC-8) |
| Site lab steps | reader | Readers of the home page; `internal/le/site/browsertest/router_lab_test.go` | Typed and asserted lines | Converted (AC-8) |
| `le` dispatch selftest live spelling | writer | `internal/le/cli/dispatch/selftest.go` `liveCommands` | `show bgp rib` | `show rib bgp` (AC-10) |
| `le` dispatch selftest live spelling | reader | The selftest resolver over the command registry | Must resolve | Resolves the living spelling (AC-10) |
| Synthetic fixes and literals | writer | `le/cli/catalog/render_test.go`, `le/doc/yangcontract/command_surfaces_test.go`, `le/site/catalogfields_test.go`, `test/runner/netns_child_test.go`, `test/mock/tacacs/acct_command_test.go` | Example strings | Lines `show rib` admits, inputs and expectations together (AC-10) |
| Synthetic fixes and literals | reader | The assertions of the same tests and the renderers they drive | Expected text | Rewritten with the inputs (AC-10) |
| Comments naming the spelling | writer | `le/doc/yangcontract/usage.go`, `le/test/integration/stress.go`, the checker and fixture comments | Comment text | A living example; the stress comment names the Looking Glass line child 12 gives it (AC-10) |
| Comments naming the spelling | reader | Developers reading the code; no program reads them | - | Read the corrected text (AC-10) |
| Captured publication | writer | gh-pages 2fa8fa2ad, captured as `internal/le/site/testdata/published-*` | A dated publication | Preserved (D-3) |
| Captured publication | reader | The renderer tests (`commands_test.go`, `config_test.go`, `docs_test.go`, `equivalents_test.go`) | Renderer inputs and goldens | Unchanged (D-3) |
| Archived incident spec | writer | Commit 2616478e64, archived as `internal/le/spec/design/testdata/incident-pipe-chain.md` | Archived spec text | Preserved (D-3) |
| Archived incident spec | reader | `internal/le/spec/design/incident_test.go` | Replayed verbatim | Unchanged (D-3) |

### Integration Points
- The `bgp` provider of child 4, the `bmp` provider of child 6 and `sysrib`'s `show rib rpf` of child 3: every converted line names only their declared keys and views, or `show rib`'s shared ones.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every sender keeps its dispatch path |
| No unintended coupling (components stay isolated) | Yes | No import changes |
| No duplicated functionality (extends existing, does not recreate) | Yes | Literals, constants, grants and one projection converted |
| Zero-copy preserved where applicable (refs, not copies) | N-A | Test tooling |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | N-A | No registration |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | No list of protocols is added |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Children 4, 5, 6, 11, 12, 13 and 14 land in one implementation commit | Child 4 A-1; child 6 D-1; main session split of 2026-12-15 and its review (R2) | A sender is left on a deleted path | The shared commit | confirmed (`e78b5dc8b7` landed all seven children together) |
| A-2 | The `bgp` provider declares the views and keys these senders use (`received`, `advertised`, `sent-received`, `candidates`, `best`, `adj-rib-in`, `status`, `count`, `peer`, `community`, `exact`, `longest-match`, `prefix`, `family`), and `show rib rpf` keeps `family <f> address <a>` | Child 4 AC-2, AC-3; child 3 (takes over `rpfLookup`'s behavior) | A converted line is refused | AC-1, AC-3 | confirmed (`show_rib_provider.go`, `ze-sysrib-cmd.yang`, and passing functional + interop suites) |
| A-3 | A plugin's line meets two checks built from its grants: the bus send gate on the typed line and the dispatcher's authorization of the line as read, which child 2 makes `show rib \| limit protocol <p> ...`; a plugin typing that canonical line under the grant `cli:show rib \| limit protocol <p>` passes both, and a line naming another protocol fails both | Code read 2026-12-15: `dispatchCommandPeerResponse` -> `checkEngineOpBusSend` matches the normalized typed line by `cliPrefixMatchesFold`; `dispatchLine` -> `isAuthorized` -> `authorizePluginIdentity` matches the tokens joined by `aaa.CanonicalCommand` (a lone `\|` unquoted) by `Entry.matches`, word prefix at a space boundary, against `compiledFilterToCommandProfile`'s prefixes, with no RBAC store too (`authorizeWithNilStore`); `events.SplitMessageName` (through `validMessagePartName`) admits `\|` in a `cli:` message name, as `CheckMessageSendDecls` requires; `aaa.NewCommandPrefixAuthorizer` matches the same way (word prefix at a space boundary) but no production path calls it. Child 2 for the canonical line as read | Every converted plugin line is refused, or a narrow grant admits another protocol's line | AC-6 `.ci` runs, AC-12 | confirmed (`redistExplicitSourceGrantDriver`, `redistExplicitSourceGrantServes` in `internal/test/fixture/plugin_narrow_grant_corpus.go`, `test/plugin/redistribute-explicit-attach-kept.ci`) |
| A-4 | Child 11 writes the RPKI observer's line (`helper.go`, its AC-14) in the canonical form `show rib \| limit protocol bgp \| adj-rib-in`, which the observer's grant of this child covers | D-1, D-5; child 4 D-3 (code senders send the canonical line) | The observer's line is refused by the bus send gate and the RPKI interop check reads nothing | The RPKI interop scenario rerun | confirmed (`internal/le/interoplab/bgp/helper.go`, `runRPKIObserver` declares `cli:show rib \| limit protocol bgp` and `observeRPKI` dispatches `show rib \| limit protocol bgp \| adj-rib-in`) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A line keeps the bare default and silently reads received rows where it read sent-received | An interop or fixture assertion on an advertised route goes red, or, worse, stays green on fewer rows | D-2 applied per line from `parsePipelineOperations` |
| R-2 | A plugin types the sugar, or holds a grant on the sugar (`cli:show rib bgp`) or only `cli:show bgp`: the bus send gate refuses the sugar line under the canonical grant, and the dispatcher refuses the canonical line as read under a sugar grant | The fixture's `.ci` fails on an authorization refusal naming the line | D-1 and D-4 applied to every plugin sender; the AC-6 audit of every plugin sending a converted line; AC-12 proves the grant against both checks |
| R-3 | A converted catalog-fixture assertion proves less than before | The test judge | Every assertion moved to the declaration that now carries its fact; one with no carrier goes to the test judge |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Interop scenarios, functional tests driven by fixtures, the chaos check, demo validation, the site lab steps |
| How is it reverted? | Standard revert of the commit shared with children 4, 5, 6, 11, 12, 14 |
| Who else touches this path? | Child 5 (row readers in `interoplab/bgp` and `fixture`), child 11 (Adj-RIB-In lines in five files), children 7 to 10 (their own spellings in the same directories) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| A fixture dispatching `show rib \| limit protocol bgp \| received \| count` | -> | the `bgp` provider through the dispatcher | the `test/plugin` tests running `plugin_fixture_16.go` |
| The BMP fixture driver | -> | `show rib \| limit protocol bmp \| limit peer <key>` | the `test/plugin` BMP ingest tests running `plugin_fixture_04_bmp.go` |
| The narrow-grant fixture | -> | its `cli:show rib \| limit protocol bgp` grant, through the bus send gate and the dispatcher's authorization | `test/plugin/redistribute-explicit-attach-kept.ci`, which runs `plugin/redistribute-explicit-source-grant` (AC-12) |
| The chaos harness | -> | `CheckLiveRIB` | `internal/chaos/inprocess` tests |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Every BGP interop checker line in `internal/le/interoplab/bgp` that names `show bgp rib`, `show bgp rib rpf`, a positional view or `\| sent`, outside child 11's AC-14 lines | Each runs `show rib bgp ...` or `show rib rpf ...` with every `\| limit` before every view, `\| advertised` for `\| sent`, a view only as a pipe; the checker unit tests assert the converted argv and keep their positive assertions; each interop scenario whose checker line changed passes when rerun | None |
| AC-2 | Every converted line in these directories that names no scope today and reads routes through BGP's scoped pipeline (not `\| best`, `\| status`, `\| summary`, `\| adj-rib-in`, `\| pre-policy`) | It names the scope `parsePipelineOperations` chose for it today: `\| sent-received` for a whole-table read (`zeShowBGPRIB` among them, and every no-scope line whose only narrowing is a value filter such as `\| limit prefix`, `\| limit community` or `\| limit family`, which leave the whole-table read: a no-scope `show bgp rib \| limit prefix 10.` becomes `... \| limit prefix 10. \| sent-received`), `\| candidates` for a line carrying `\| limit community-list`, `\| limit as-path-list`, or `\| recursive` or `\| depth` of 2 or more over a lookup walk, and no scope where today's default was `received`; the scope follows every `\| limit`; each such sender reads the same rows it read before | None |
| AC-3 | Every fixture line in `internal/test/fixture` naming `show bgp rib`, `show bgp rib rpf` or `\| sent`, the shapes tables included | Each dispatches the canonical `show rib \| limit protocol bgp ...` or `show rib rpf ...` by D-1 and AC-2; every `.ci` test that runs a converted fixture passes with its assertions | None |
| AC-4 | The BMP fixture driver over two streams of one peer and over a two-octet AS peer | It polls `show rib \| limit protocol bmp \| limit peer <key>` for each key `show bmp \| peers` lists, finds `10.0.0.0/24` on each stream and `10.0.1.0/24` with the path 65002 65003; `show bmp \| rib` still finds the route | None |
| AC-5 | `plugin_fixture_command_catalog.go` with the catalog configuration | Every assertion it held about `bgp-rib`'s `show bgp rib` and `show bgp rib rpf` declarations (answer shape, column order, address fields, pipe operations) is made of the declaration that now carries that fact (`show rib`, `show rib rpf`, the `bgp` provider); none is dropped without the test judge | None |
| AC-6 | The Stage 1 send grants of every fixture and interop plugin that dispatches a converted line | Each plugin types the canonical form (D-1), and its grant set covers every line it sends, by word prefix of the typed line and of the line as read: `cli:show rib \| limit protocol bgp` for BGP's lines (the RPKI observer's included), `cli:show rib rpf` for an RPF lookup, `cli:show rib \| limit protocol bmp` for the BMP driver where it holds no wider grant; no grant names a deleted path or the sugar, and none is wider than before; the narrow-grant fixture holds `cli:show rib \| limit protocol bgp` in place of `cli:show bgp rib` | None |
| AC-7 | The chaos harness at settle | `CheckLiveRIB` executes `show rib \| limit protocol bgp \| status` and reads `running`, `routes-in`, `routes-out` as today; its violation texts name that line | None |
| AC-8 | The terminal-demo validators and scenarios outside child 11's lines; the site home page lab steps and `router_lab_test.go` | Each runs or tells the reader to run `show rib bgp \| best \| no-more`, `show rib bgp \| adj-rib-in \| json \| no-more`, `show rib bgp \| received`, `show rib bgp \| advertised`; the demo validation and the browser test pass | None |
| AC-9 | `TestGRRetentionBIRDReplaysTheLabRecording` | The projection maps the recorded argvs `show bgp rib status` and `show bgp rib \| received` onto the converted lines, and their recorded answers onto the row shape child 5 gives them, as it already maps the recorded status envelopes; the recording is byte for byte unchanged and the replayed verdict equals the recorded one | The recorded-argv literals inside the projection function, which name what the recording holds |
| AC-10 | `liveCommands` of the `le` dispatch selftest; the synthetic fixes and literals of `le/cli/catalog`, `le/doc/yangcontract`, `le/site`, `test/runner`, `test/mock/tacacs`; the comments of `usage.go`, `stress.go`, the checkers and the fixtures | `liveCommands` names `show rib bgp`, which resolves; each synthetic fix names a line the `show rib` declaration admits, inputs and expectations together; each comment names a living spelling and stays true (the stress comment names the Looking Glass's `show rib \| limit protocol bgp \| limit family <f> \| best`); each test keeps its assertions and passes | None |
| AC-11 | `git grep 'show bgp rib'` and `git grep 'show-bgp-rib'` over `internal/le`, `internal/test`, `internal/chaos` after AC-1..AC-10 | Every sender and text found by the census names a living spelling (`show rib \| limit protocol bgp`, `show rib \| limit protocol bmp`, `show rib bgp`, `show rib rpf`), and the grep returns only the survivors | `internal/le/site/testdata/published-*` (the capture of gh-pages 2fa8fa2ad, D-3); `internal/le/interoplab/bgp/testdata/bgp-gr-retention-bird/*.jsonl` (the lab recording, D-3) and the AC-9 literals; `internal/le/spec/design/testdata/incident-pipe-chain.md` (the archived spec, D-3) |
| AC-12 | The narrow-grant fixture `plugin/redistribute-explicit-source-grant`, holding `cli:show rib \| limit protocol bgp` and no other `show rib` grant, run by `test/plugin/redistribute-explicit-attach-kept.ci` | Its canonical BGP line (`show rib \| limit protocol bgp \| sent-received \| count`) passes the bus send gate and the dispatcher's authorization of the line as read and answers done with BGP's count; its line naming another protocol (`show rib \| limit protocol static \| count`) is refused, the refusal naming the line and the missing grant, and no answer reaches the plugin; the fixture fails if the first is refused or the second answered | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs a BGP interop scenario that checks Ze's table | checker -> `ze cli -c "show rib bgp \| sent-received"` -> `bgp` provider | the rerun scenario |
| 2 | Follows the home page lab and lists received routes | `show rib bgp \| received` | `router_lab_test.go` |
| 3 | Runs a functional test whose plugin reads BMP routes | fixture -> `show rib \| limit protocol bmp \| limit peer <key>` | the BMP ingest `.ci` tests |
| 4 | Runs a plugin granted only BGP's routing-table lines | fixture -> `show rib \| limit protocol bgp ...` accepted, `show rib \| limit protocol static ...` refused | `test/plugin/redistribute-explicit-attach-kept.ci` (AC-12) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| Converted `internal/le/interoplab/bgp` checker tests (`check_*_test.go`, `ze_piped_rows_test.go`, `bgp_test.go`) | AC-1, AC-2 | |
| `TestGRRetentionBIRDReplaysTheLabRecording` | AC-9 | |
| Converted `le/cli/catalog`, `le/doc/yangcontract`, `le/site`, `le/site/terminaldemo`, `test/runner`, `test/mock/tacacs` tests | AC-8, AC-10 | |
| `internal/chaos/inprocess` tests | AC-7 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| None | No numeric input added | - | - | - |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| Every `.ci` test that runs a converted fixture (found from the fixture names the converted files register) | `test/plugin/`, `test/ui/` | AC-3..AC-6, story 3 | |
| `redistribute-explicit-attach-kept` (its fixture driver gains the accepted and the refused `show rib` line) | `test/plugin/` | AC-12, story 4 | |
| `le` dispatch selftest | `./le cli dispatch check` | AC-10 | |
| Router-lab browser test | `internal/le/site/browsertest` | AC-8, story 2 | |

### Interop Tests (Scope: protocol)
No protocol behavior changes. The checkers whose lines change are rerun in their scenarios (story 1), named at implementation from the scenarios that register them.

## Subsystems changed
- `internal/le/interoplab/bgp` - checker lines, the RPKI observer's send grant, the recording projection, tests and comments
- `internal/test/fixture` - fixture lines, the BMP driver, the catalog fixture's assertions, send grants, comments
- `internal/chaos/inprocess` - `CheckLiveRIB`
- `internal/le/site/terminaldemo` - validator and scenario lines
- `internal/le/site` - home page lab steps, synthetic fixes in tests
- `internal/le/site/browsertest` - the router-lab test lines
- `internal/le/cli/dispatch` - selftest `liveCommands`
- `internal/le/cli/catalog` - synthetic fix in a test
- `internal/le/doc/yangcontract` - synthetic fixes in a test, a comment
- `internal/le/test/integration` - a comment
- `internal/test/runner` - an argv literal in a test
- `internal/test/mock/tacacs` - an accounting literal in a test

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No YANG change |
| YANG validation constraints | N-A | None |
| YANG custom validators | N-A | None |
| CLI commands/flags | N-A | Child 4 |
| CLI grammar (keyword before value) | N-A | None |
| Editor autocomplete | N-A | None |
| Functional test for new RPC/API | Yes | The `.ci` tests running converted fixtures |
| Pipe completeness | Yes | Every line keeps `\| limit` before views |
| Env var registration | N-A | None |
| Doctor check for runtime dependencies | N-A | None |
| Doctor code per problem class | N-A | None |
| Prometheus counters/metrics | N-A | None |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | None |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | Child 4 |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | No | The site home page lab steps are generated by `internal/le/site/homebody.go` (AC-8) |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | Lines only; no harness behavior |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | No | None |
| 13 | Route metadata keys added/changed? | No | Child 5 |
| 14 | Prometheus counters/metrics changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors spec plan/release/features/spec-show-rib-13-bgp-tooling-senders.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | No | Pages naming `show bgp rib` are child 4's (its AC-10) |

## Design presentation

### What changes
- **Interop checkers and fixtures:** every line on `show rib bgp ...`, `show rib rpf ...` or `show rib bmp ...`, `| limit` first, the scope named where the default changed under it.
- **Grants:** each test plugin types the canonical line and holds `cli:show rib | limit protocol <p>`, which both the bus send gate and the dispatcher accept; a narrow-grant test proves another protocol's line refused.
- **Demos, site lab, chaos, selftest, synthetic texts:** the living spelling.
- **Kept:** the lab recording, the 2fa8fa2ad capture and the archived incident spec.

### Before and after

| Operator intent | Before | After |
|-----------------|--------|-------|
| Interop check that a prefix is in Ze's table | `show bgp rib` | `show rib bgp \| sent-received` |
| Fixture counts routes received with a community | `show bgp rib \| received \| limit community 65000:100 \| count` | `show rib \| limit protocol bgp \| limit community 65000:100 \| received \| count` |
| Interop check of the routes Ze sent | `show bgp rib \| sent` | `show rib bgp \| advertised` |
| Fixture plugin's grant | `cli:show bgp rib` | `cli:show rib \| limit protocol bgp` |

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Plugins send the sugar `show rib bgp ...` | The bus send gate judges the typed line and the dispatcher the canonical line as read, so the sugar needs a grant on the sugar and one on the canonical line: two grants for one read, and the sugar grant alone fails the dispatcher's check |
| Every tooling line canonical, the CLI senders included | The interop checkers, demos and site lab stand in for an operator, whose spelling child 4 D-3 gives as the sugar; they hold no plugin grant, so keeping the sugar keeps it under test |
| Leave bare lines bare | The default moves from `sent-received` to `received`, so a bare line would silently prove something else (`ai/rules/principles.md`) |
| Rewrite the recording, the capture and the archive | Each is a record of a day's run, publication or spec; a rewrite would make it claim what never happened, and the recording already has a projection for this |
| Grant `cli:show rib` to every fixture | Wider than today's grants; the narrow-grant fixture would no longer prove narrowness |

### Decisions of this child

| ID | Decision | Reason |
|----|----------|--------|
| D-1 | The spelling follows the route. A line a plugin or an in-process harness dispatches (every fixture line, the RPKI observer, the BMP fixture driver, the chaos check) types the canonical form: `show bgp rib` -> `show rib \| limit protocol bgp`, `show bgp rib \| limit protocol bmp` -> `show rib \| limit protocol bmp`. A line typed into the CLI as an operator would (the interop checkers' `ze cli -c`, the demos, the site lab, comments that show an operator's line) types the sugar: `show bgp rib` -> `show rib bgp`. Both: `show bgp rib rpf` -> `show rib rpf`, a positional view word -> its pipe, `\| sent` -> `\| advertised`, every `\| limit` before every view | Child 4 D-3 (code senders send the canonical line; operator texts and tests show the sugar); a plugin's line meets two checks (D-4); the 2026-12-12 row; child 4 AC-6 (a view is reached only through the pipe) |
| D-2 | A line relying on today's no-scope default names that scope (AC-2) | Bare `show rib bgp` answers received routes (child 4 AC-1); the sender keeps its answer |
| D-3 | The lab recording, the 2fa8fa2ad capture and the archived incident spec stay; the recording's replay projects its argvs | Each records what was true on its day (`ai/META-DECISIONS.md`: a history record is never rewritten); the projection is the existing mechanism |
| D-4 | A plugin that dispatches a provider line holds the one narrow grant `cli:show rib \| limit protocol <p>` (and `cli:show rib rpf` for an RPF lookup), as narrow as before; the chaos check holds none, since `ExecuteCommand` dispatches with no plugin identity | The line meets two checks built from the grants, each by word prefix: the bus send gate on the typed line (`checkEngineOpBusSend`, `cliPrefixMatches`) and the dispatcher's authorization of the line as read against the profile compiled from the filter (`authorizePluginIdentity`, `compiledFilterToCommandProfile`, also under `authorizeWithNilStore`); the canonical typed line is the line as read, so the grant prefixes both; a `\|` in a grant is accepted by `events.SplitMessageName` and matched as plain text at a space boundary by both |
| D-5 | Excluded: child 11's AC-14 lines (child 11 writes the RPKI observer's line in the canonical form D-1 gives a plugin, which the observer's grant of this child covers, A-4), child 5's and child 11's readers of live answers, and every existing `.ci` text (child 4 AC-10). One exception touches a row: AC-9's test projection reshapes the answers the lab recording holds into child 5's departing row shape, because the replayed checker reads that shape once child 5 converts it | One owner per line in the shared commit; the recording is a record (D-3), so its replay is projected, never rewritten |

### Choices for Thomas

None open.

### Documents departed from

None.

## Implementation Steps

1. **Phase: interop** -- convert the constants, literals, grant and projection of `interoplab/bgp`, applying D-2 per line from `parsePipelineOperations`.
   - Tests: AC-1, AC-2, AC-9
2. **Phase: fixtures** -- convert the fixture lines to the canonical form, the BMP driver, the catalog fixture and the grants; add the accepted and the refused line to the narrow-grant driver.
   - Tests: AC-3..AC-6 and AC-12 through the `.ci` tests running them
3. **Phase: the rest** -- chaos, demos, site, selftest, synthetic texts and comments; run the AC-11 grep. In one commit with children 4, 5, 6, 11, 12, 14 (A-1).
   - Tests: AC-7, AC-8, AC-10, AC-11

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-12 each at file:line |
| Correctness | Each line keeps the scope and answer it had |
| Data flow | Grants cover every converted plugin line on both checks; no plugin types the sugar |
| Rule: no-layering | No sender keeps a `show bgp rib` line beside the new one |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Converted tooling lines | AC-1..AC-10 tests |
| Only survivors name `show bgp rib` | AC-11 grep |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Authorization | No grant wider than before |
| Input validation | N-A: tooling literals |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails on behavior mismatch | Re-read the source in Current Behavior; if misunderstood -> RESEARCH |
| A decision of child 4, 5, 6 or 11 does not fit | DESIGN of that child |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The default scope moving under a bare line is the trap of this conversion: a checker would keep passing while reading another table, so each bare line names the scope it read.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Canonical line and grant for plugin senders, sugar for CLI senders | Sugar everywhere; canonical everywhere | A plugin's line meets the bus send gate and the dispatcher's check, and only the canonical grant prefixes both; operator lines show the sugar (child 4 D-3) |

## Known Limitations
- None.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-12 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/le/interoplab/bgp/`, `./le test unit pkg path ./internal/test/fixture/`, `./le test unit pkg path ./internal/chaos/inprocess/`, `./le test unit pkg path ./internal/le/site/`, `./le test unit pkg path ./internal/le/site/terminaldemo/`, `./le test unit pkg path ./internal/le/cli/dispatch/`, `./le test unit pkg path ./internal/le/cli/catalog/`, `./le test unit pkg path ./internal/le/doc/yangcontract/`, `./le test unit pkg path ./internal/test/runner/`, `./le test unit pkg path ./internal/test/mock/tacacs/`, the `.ci` tests running converted fixtures, the rerun interop scenarios, `./le cli dispatch check`
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] **Commit:** the main session commits the set; this child's implementation commit is shared with children 4, 5, 6, 11, 12, 14

---

## Implementation Summary

### What Was Implemented
- Landed in shared commit `e78b5dc8b7` (`bgp, bmp, rib: move BGP, BMP, and Adj-RIB-In onto show rib`) alongside children 4, 5, 6, 11, 12, and 14 (with companion MCP wait-established array-decoding fix in `d0299bcd5d`).
- **BGP interop checkers (`internal/le/interoplab/bgp`):** Converted `zeShowBGPRIB` (`names.go`) to `show rib bgp | sent-received`, `zeShowBGPRIBStatus` (`names.go`) to `show rib bgp | status`, `| sent` to `| advertised` (`checkRFC2545NeighborConditionFlip`, `check_rfc2545_neighbor_flip.go`), every `zeCommand(...)` literal to `show rib bgp ...` with `| limit` before views, and the RPKI observer grant (`runRPKIObserver`, `helper.go`) to `cli:show rib | limit protocol bgp` matching its canonical dispatch (`observeRPKI`, `helper.go`). Extended `projectGRRetentionPeerDetail` and `projectGRRetentionReceivedLine` (`check_gr_retention_bird_test.go`) to project both recorded `show bgp rib status` and `show bgp rib | received` argvs and rows onto the living `show rib bgp` argvs and Spec 5 row shape while leaving the lab recording byte-for-byte intact.
- **Fixtures and plugin drivers (`internal/test/fixture`):** Converted all fixture plugin dispatches to canonical `show rib | limit protocol bgp ...` / `show rib | limit protocol bmp ...` / `show rib rpf ...` (with explicit scopes per D-2), converted BMP multi-stream and two-octet AS polling in `bmpIngestStreams04` and `bmpIngestTwoOctet04` (`plugin_fixture_04_bmp.go`), updated `plugin_fixture_command_catalog.go` (`catalogCommandRib`, `catalogCommandRibRPF`, `catalogCheckExactPathWins`) and shapes tables (`ui_fixture_show_bgp_declared_shapes.go`, `ui_fixture_show_bgp_plugin_shapes.go`), narrowed grants (`redistExplicitSourceGrantDriver` in `plugin_narrow_grant_corpus.go`, removed deleted `cli:show bgp rib` from `fixture06Registration` in `plugin_fixture_06.go` keeping pre-existing `cli:show rib`), and added the AC-12 positive/negative narrow-grant proof in `redistExplicitSourceGrantServes` (`plugin_narrow_grant_corpus.go`).
- **Chaos, site, demos, dispatch selftest, and synthetic tests:** Converted `StateChecker.CheckLiveRIB` (`internal/chaos/inprocess/state_checker.go`), `homeTemplate` (`internal/le/site/homebody.go`), `TestHomepageRouterLabStartsOnClick` (`internal/le/site/browsertest/router_lab_test.go`), `validateRIBFIB` (`internal/le/site/terminaldemo/validate_runtime.go`), `requireRPKITransit` and `requireIRRState` (`scenarios_routing.go` via `showAdjRIBIn` in `validate_rpki.go`), `liveCommands` (`internal/le/cli/dispatch/selftest.go`), and synthetic literals/comments in `le/cli/catalog/render_test.go` (`TestRenderIncludesDeclaredFailuresAndHiddenSection`), `le/doc/yangcontract/command_surfaces_test.go` (`TestCommandSurfacesValidateDeclaredFailures`), `le/doc/yangcontract/usage.go` (`usageMarkers`), `le/site/catalogfields_test.go` (`TestCLIReferenceHiddenCommandFailuresSection`), `le/test/integration/stress.go` (`stressReach`), `test/runner/netns_child_test.go` (`TestANetnsHelperOfADroppedTestRunsAsTheTestUser`), and `test/mock/tacacs/acct_command_test.go` (`TestAcctRecordCarriesTheCommand`).

### Bugs Found/Fixed
- In `d0299bcd5d` (`internal/test/cli/cmd_mcp_calls.go`, `waitEstablished` / `waitPeers`): MCP wait helpers decoded `show bgp peer` only as an object; updated to decode the JSON array first with envelope fallback.
- No bugs found in Spec 13 during inline closure review.

### Documentation Updates
- None owed by this spec: Spec 13 converts tooling/test senders only; user-facing CLI/guide/command-catalogue updates landed under `spec-show-rib-4-bgp-commands` in `e78b5dc8b7`, and the generated site home-page lab steps were updated in `internal/le/site/homebody.go` (AC-8).
- `git grep -n 'show bgp rib' docs/` returns only the 7 historical `## Design decisions` rows in `docs/architecture/api/commands.md` and `docs/architecture/cli/command-completion.md` (explicit survivors per child 4 AC-10).
- `./bin/le-show-rib/le doc check all`: passed YANG/handler contract (574 commands), command usage, help shape, source anchors (7012 paths, 992 packages), rules render/round-trip/gate-map/format/digest, discovery indexes (646 docs, 16675 paths), hierarchy, coverage, journal, and digest anchors (3189 anchors across 23 digests). (In the sandbox, `doc-drift` could not stat `../wiki/` and `../gh-pages/` outside the workspace.)

### Deviations from Plan
- `bgpRSFastpathReplay03` (`internal/test/fixture/plugin_fixture_03_fastpath_replay.go`) previously polled `show bgp rib rpf` only as a proxy to check that `10.20.30.0/24` reached `bgp-rib`'s Loc-RIB (without loading `sysrib`). It now polls `show rib | limit protocol bgp | best` and checks `routes-selected >= 1` and `prefix == bgpRSFastpathReplayPrefix03 && selected == true`, while actual RPF lookup assertions stay on `show rib rpf family <f> address <a>` in `plugin_fixture_14.go`.
- `plugin/fib-recursive` (`fixture06Registration`, `internal/test/fixture/plugin_fixture_06.go`) already held `{Message: "cli:show rib"}` prior to `e78b5dc8b7` to cover `show rib | best`, `show rib | ecmp`, and `show rib nexthop`; deleting `{Message: "cli:show bgp rib"}` left its grant strictly no wider than before and covers `show rib | limit protocol bgp ...` as well.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Convert BGP interop checkers to `show rib bgp ...` with explicit scopes and `\| limit` before views | Done | `internal/le/interoplab/bgp/names.go` (`zeShowBGPRIB`, `zeShowBGPRIBStatus`), `checkers.go`, `check_*.go` | `zeShowBGPRIB = "show rib bgp \| sent-received"`, `zeShowBGPRIBStatus = "show rib bgp \| status"`, `\| sent` -> `\| advertised` |
| Convert test fixtures to canonical `show rib \| limit protocol <p>` / `show rib rpf` and narrow Stage 1 grants | Done | `internal/test/fixture/constants.go` (`cmdShowBGPRIB*`), `plugin_narrow_grant_corpus.go` (`redistExplicitSourceGrantDriver`, `redistExplicitSourceGrantServes`), `plugin_fixture_*.go` | Zero sugar plugin dispatches; zero `cli:show bgp rib` grants |
| Convert BMP fixture driver (`bmpIngestStreams04`, `bmpIngestTwoOctet04`) | Done | `internal/test/fixture/plugin_fixture_04_bmp.go` (`bmpIngestStreams04`, `bmpIngestTwoOctet04`) | Polls `show rib \| limit protocol bmp \| limit peer <key>` |
| Convert chaos live-RIB check (`CheckLiveRIB`) | Done | `internal/chaos/inprocess/state_checker.go` (`StateChecker.CheckLiveRIB`) | Dispatches `show rib \| limit protocol bgp \| status` and names it in violation text |
| Convert demo validators, site lab steps, and browser test | Done | `internal/le/site/homebody.go` (`homeTemplate`), `browsertest/router_lab_test.go` (`TestHomepageRouterLabStartsOnClick`), `terminaldemo/validate_runtime.go` (`validateRIBFIB`), `scenarios_routing.go` (`requireRPKITransit`, `requireIRRState`) | Operator sugar `show rib bgp ...` |
| Convert `le` dispatch selftest, synthetic test literals, and comments | Done | `internal/le/cli/dispatch/selftest.go` (`liveCommands`), `le/cli/catalog/render_test.go`, `le/doc/yangcontract/command_surfaces_test.go`, `usage.go`, `le/site/catalogfields_test.go`, `le/test/integration/stress.go`, `test/runner/netns_child_test.go`, `test/mock/tacacs/acct_command_test.go` | All converted; zero remaining `show bgp rib` outside D-3 survivors |
| Preserve history records (BIRD lab recording, 2fa8fa2ad capture, archived incident spec) | Done | `internal/le/interoplab/bgp/testdata/bgp-gr-retention-bird/*.jsonl`, `internal/le/site/testdata/published-*`, `internal/le/spec/design/testdata/incident-pipe-chain.md` | Unchanged byte for byte; replay projection extended in `projectGRRetentionPeerDetail` (`check_gr_retention_bird_test.go`) |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `names.go` (`zeShowBGPRIB`, `zeShowBGPRIBStatus`), `check_rfc2545_neighbor_flip.go` (`checkRFC2545NeighborConditionFlip`), `check_srv6_resolvability.go` (`checkSRv6ResolvabilityFRR`); Docker interop passed on `claude` at `8ddfc7d5e3` (`bgp-srv6-resolvability-frr`, `bgp-ecmp-frr`, `bgp-cluster-list-length-bird`) | All non-AC-14 checker lines use `show rib bgp ...` with `\| limit` before views and `\| advertised` for `\| sent` |
| AC-2 | Done | `names.go` (`zeShowBGPRIB`), `plugin_fixture_13_rib.go`, `plugin_fixture_15_show.go`, `plugin_fixture_16_pipe_chain.go`, `ui_fixture_display_fill_filtered_command.go` | Whole-table reads name `\| sent-received`; bare `cmdShowBGPRIB` used solely in `plugin_fixture_13_rib.go` (`scope-default`) to assert default `received` |
| AC-3 | Done | `internal/test/fixture/` (converted in `e78b5dc8b7`), `test/plugin/*.ci` (14 runnable Linux-only `.ci` + QEMU `rpki-revalidate-selected-route.ci` passed on `claude`; 10 new + updated BMP `.ci` passed 80/80 stress-repro on Mac) | Every plugin-dispatched fixture uses canonical `show rib \| limit protocol bgp ...` or `show rib rpf ...` |
| AC-4 | Done | `internal/test/fixture/plugin_fixture_04_bmp.go` (`bmpIngestStreams04`, `bmpIngestTwoOctet04`); `test/plugin/bmp-lg-ingest.ci` | Polls `show rib \| limit protocol bmp \| limit peer <key>`; preserves `containsPrefix04`, `hasRoute04`, and AS path `65002`/`65003` checks |
| AC-5 | Done | `internal/test/fixture/plugin_fixture_command_catalog.go` (`catalogCommandRib`, `catalogCommandRibRPF`, `catalogCheckExactPathWins`); `test/plugin/command-catalog-plugin-shape.ci` | Asserts shape (`tab`/`doc`), 14 core columns, RPF columns, address fields, `bgp` provider `received` operation, and RPF empty filter floor on both daemon and client surfaces |
| AC-6 | Done | `internal/le/interoplab/bgp/helper.go` (`runRPKIObserver`), `internal/test/fixture/plugin_narrow_grant_corpus.go` (`redistExplicitSourceGrantDriver`), `internal/test/fixture/plugin_fixture_06.go` (`fixture06Registration`) | `git grep 'cli:show bgp rib'` empty; grants cover canonical lines and are no wider than before |
| AC-7 | Done | `internal/chaos/inprocess/state_checker.go` (`StateChecker.CheckLiveRIB`) | Executes `show rib \| limit protocol bgp \| status` and names it in both violation messages |
| AC-8 | Done | `internal/le/site/terminaldemo/validate_runtime.go` (`validateRIBFIB`), `scenarios_routing.go` (`requireRPKITransit`, `requireIRRState`), `validate_rpki.go` (`showAdjRIBIn`), `internal/le/site/homebody.go` (`homeTemplate`), `internal/le/site/browsertest/router_lab_test.go` (`TestHomepageRouterLabStartsOnClick`) | Operator sugar lines match AC-8 verbatim |
| AC-9 | Done | `internal/le/interoplab/bgp/check_gr_retention_bird_test.go` (`projectGRRetentionPeerDetail`, `projectGRRetentionReceivedLine`) | Projects both `show bgp rib status` (3 queries) and `show bgp rib \| received` (3 queries + Spec 5 `attributes` layout + `limit protocol bgp` chain step); recording untouched |
| AC-10 | Done | `selftest.go` (`liveCommands`), `render_test.go`, `command_surfaces_test.go`, `usage.go` (`usageMarkers`), `catalogfields_test.go`, `stress.go` (`stressReach`), `netns_child_test.go`, `acct_command_test.go` | All live spellings and comments updated |
| AC-11 | Done | `git grep -l 'show bgp rib' internal/le internal/test internal/chaos` and `git grep -l 'show-bgp-rib' internal/le internal/test internal/chaos` | Returns ONLY the exact permitted survivors: `check_gr_retention_bird_test.go` (AC-9 literals), `testdata/bgp-gr-retention-bird/*.jsonl`, `internal/le/site/testdata/published-*`, `internal/le/spec/design/testdata/incident-pipe-chain.md` |
| AC-12 | Done | `internal/test/fixture/plugin_narrow_grant_corpus.go` (`redistExplicitSourceGrantDriver`, `redistExplicitSourceGrantServes`); `test/plugin/redistribute-explicit-attach-kept.ci` | Dispatches accepted `show rib \| limit protocol bgp \| sent-received \| count` (asserts `done` + non-nil `count`) and refused `show rib \| limit protocol static \| count` via `busExpectCLIUndeclared` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Converted `internal/le/interoplab/bgp` checker tests | Done | `internal/le/interoplab/bgp/*_test.go` | Includes `bgp_test.go`, `check_*_test.go`, `ze_piped_rows_test.go` |
| `TestGRRetentionBIRDReplaysTheLabRecording` | Done | `internal/le/interoplab/bgp/check_gr_retention_bird_test.go` | With `Weakening-approved:` trailer in `e78b5dc8b7` |
| Converted `le/cli/catalog`, `le/doc/yangcontract`, `le/site`, `le/site/terminaldemo`, `test/runner`, `test/mock/tacacs` tests | Done | Same packages | All converted in `e78b5dc8b7` |
| `internal/chaos/inprocess` tests | Done | `internal/chaos/inprocess/state_checker_test.go`, `runner_test.go` | Calls `StateChecker.CheckLiveRIB` via `runner.go` |
| `.ci` tests running converted fixtures | Done | `test/plugin/`, `test/ui/`, `test/reload/` | Verified on `claude` + Mac 80/80 stress-repro |
| `redistribute-explicit-attach-kept` | Done | `test/plugin/redistribute-explicit-attach-kept.ci` | Exercises AC-12 accepted + refused `show rib` lines |
| `le` dispatch selftest | Done | `internal/le/cli/dispatch/selftest.go` (`./le cli dispatch check`) | Checks `show rib bgp` in `liveCommands` |
| Router-lab browser test | Done | `internal/le/site/browsertest/router_lab_test.go` | Asserts `show rib bgp \| received` and `show rib bgp \| advertised` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 12 declared directories under `## Subsystems changed` | Done | `internal/le/interoplab/bgp`, `internal/test/fixture`, `internal/chaos/inprocess`, `internal/le/site/terminaldemo`, `internal/le/site`, `internal/le/site/browsertest`, `internal/le/cli/dispatch`, `internal/le/cli/catalog`, `internal/le/doc/yangcontract`, `internal/le/test/integration`, `internal/test/runner`, `internal/test/mock/tacacs` all converted in `e78b5dc8b7` |

### Audit Summary
- **Total items:** 27 (7 task requirements + 12 ACs + 8 TDD plan entries)
- **Done:** 27
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (documented in Deviations from Plan: `bgpRSFastpathReplay03` and `plugin/fib-recursive` pre-existing `cli:show rib`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Convert BGP interop checkers to `show rib bgp ...` with explicit scopes and `\| limit` before views | Docker real-daemon interop + unit tests | Passed on `claude` at `8ddfc7d5e3`: `bgp-srv6-resolvability-frr` (2m4s), `bgp-ecmp-frr` (1m19s), `bgp-cluster-list-length-bird` (1m25s); `zeShowBGPRIB` / `zeShowBGPRIBStatus` (`names.go`), `checkRFC2545NeighborConditionFlip` (`check_rfc2545_neighbor_flip.go`), `projectGRRetentionPeerDetail` (`check_gr_retention_bird_test.go`) |
| Convert test fixtures and BMP driver to canonical `show rib \| limit protocol <p>` / `show rib rpf` with narrow grants | Functional `.ci` tests (Linux + QEMU + stress) | 14 runnable Linux-only `test/plugin/*.ci` (17.3s) + QEMU `rpki-revalidate-selected-route.ci` (7.9s) passed on `claude`; 10 new + updated BMP `.ci` tests passed 80/80 `stress-repro` under 32 CPU burners on Mac; `bmpIngestStreams04` / `bmpIngestTwoOctet04` (`plugin_fixture_04_bmp.go`), `catalogCheckExactPathWins` (`plugin_fixture_command_catalog.go`) |
| Prove narrow plugin grant `cli:show rib \| limit protocol bgp` admits BGP and refuses other protocols on both checks | Functional `.ci` negative + positive test | `redistExplicitSourceGrantDriver` / `redistExplicitSourceGrantServes` (`internal/test/fixture/plugin_narrow_grant_corpus.go`) driven by `test/plugin/redistribute-explicit-attach-kept.ci` |
| Convert chaos check, terminal demo validators, site lab, dispatch selftest, synthetic test literals, and comments with zero unauthorized survivors | Static grep + unit/browser/selftest | `git grep -l 'show bgp rib'` and `git grep -l 'show-bgp-rib'` over `internal/le internal/test internal/chaos` return only the 3 D-3 history records + AC-9 projection literals; `StateChecker.CheckLiveRIB` (`state_checker.go`), `homeTemplate` (`homebody.go`), `TestHomepageRouterLabStartsOnClick` (`router_lab_test.go`), `validateRIBFIB` (`validate_runtime.go`), `liveCommands` (`selftest.go`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | Every in-scope item of `spec-show-rib-13-bgp-tooling-senders` is implemented in `e78b5dc8b7`. | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/show-rib-13-bgp-tooling-senders-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md` |
| `./le spec review check` | `review_gate: OK (0 code files, clean, hashes match tmp/review/show-rib-13-bgp-tooling-senders-f52ea00f-b50d-44eb-98d6-2d1ee3f3ae96.md)` |
| Rounds | 2 (implementation review R1 + R2 CLEAN on `e78b5dc8b7`, plus inline closure `/ze-review` + `/ze-review-spec` pass CLEAN) |
| Reviewer lenses used | Implementation R1/R2 independent reviewers (`5a7ef2ae`, `e5b26d3f`, `5f277cf0`, `880240eb`, `ca31f312`, `87468167`) + inline closure `/ze-review` (wiring, functional tests, doc drift, design-documents, logic, security/grants, style pass) + `/ze-review-spec` (AC-1..AC-12, TDD plan, changed-wire census, subsystems); `./bin/le-show-rib/le repo check` (0 Spec 13 issues); `./bin/le-show-rib/le test weakened check` (clean) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER, 0 ISSUE, 0 NOTE on Spec 13 files in `e78b5dc8b7` and closure record | `internal/le/interoplab/bgp/`, `internal/test/fixture/`, `internal/chaos/inprocess/`, `internal/le/site/`, `internal/le/cli/`, `internal/le/doc/yangcontract/`, `internal/test/runner/`, `internal/test/mock/tacacs/` | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/le/interoplab/bgp/names.go` | Yes | `-rw-r--r--@ 1 thomas staff 50170 17 Dec 17:11 internal/le/interoplab/bgp/names.go` |
| `internal/le/interoplab/bgp/helper.go` | Yes | `-rw-r--r--@ 1 thomas staff 28141 17 Dec 17:14 internal/le/interoplab/bgp/helper.go` |
| `internal/le/interoplab/bgp/check_gr_retention_bird_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 24899 17 Dec 14:41 internal/le/interoplab/bgp/check_gr_retention_bird_test.go` |
| `internal/le/interoplab/bgp/check_rfc2545_neighbor_flip.go` | Yes | `-rw-r--r--@ 1 thomas staff 22404 17 Dec 13:33 internal/le/interoplab/bgp/check_rfc2545_neighbor_flip.go` |
| `internal/test/fixture/plugin_fixture_04_bmp.go` | Yes | `-rw-r--r--@ 1 thomas staff 34383 17 Dec 17:23 internal/test/fixture/plugin_fixture_04_bmp.go` |
| `internal/test/fixture/plugin_fixture_16.go` | Yes | `-rw-r--r--@ 1 thomas staff 33573 17 Dec 18:45 internal/test/fixture/plugin_fixture_16.go` |
| `internal/test/fixture/plugin_fixture_command_catalog.go` | Yes | `-rw-r--r--@ 1 thomas staff 23202 17 Dec 20:06 internal/test/fixture/plugin_fixture_command_catalog.go` |
| `internal/test/fixture/plugin_narrow_grant_corpus.go` | Yes | `-rw-r--r--@ 1 thomas staff 5429 17 Dec 19:23 internal/test/fixture/plugin_narrow_grant_corpus.go` |
| `internal/chaos/inprocess/state_checker.go` | Yes | `-rw-r--r--@ 1 thomas staff 9641 17 Dec 17:16 internal/chaos/inprocess/state_checker.go` |
| `internal/chaos/inprocess/state_checker_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3763 27 Nov 15:50 internal/chaos/inprocess/state_checker_test.go` |
| `internal/le/site/homebody.go` | Yes | `-rw-r--r--@ 1 thomas staff 61834 17 Dec 17:17 internal/le/site/homebody.go` |
| `internal/le/site/browsertest/router_lab_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 48376 17 Dec 17:17 internal/le/site/browsertest/router_lab_test.go` |
| `internal/le/site/terminaldemo/validate_runtime.go` | Yes | `-rw-r--r--@ 1 thomas staff 20609 18 Dec 01:37 internal/le/site/terminaldemo/validate_runtime.go` |
| `internal/le/cli/dispatch/selftest.go` | Yes | `-rw-r--r--@ 1 thomas staff 7667 17 Dec 17:16 internal/le/cli/dispatch/selftest.go` |
| `test/plugin/test-pipe-first-last.ci` | Yes | `-rw-r--r--@ 1 thomas staff 4064 17 Dec 18:53 test/plugin/test-pipe-first-last.ci` |
| `test/plugin/bmp-lg-ingest.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2552 9 Dec 18:12 test/plugin/bmp-lg-ingest.ci` |
| `test/plugin/redistribute-explicit-attach-kept.ci` | Yes | `-rw-r--r--@ 1 thomas staff 4084 17 Dec 18:53 test/plugin/redistribute-explicit-attach-kept.ci` |
| `test/plugin/command-catalog-plugin-shape.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2928 17 Dec 19:06 test/plugin/command-catalog-plugin-shape.ci` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | BGP interop checkers send `show rib bgp ...` with `\| limit` before views and `\| advertised` for `\| sent` | `names.go` (`zeShowBGPRIB = "show rib bgp \| sent-received"`, `zeShowBGPRIBStatus = "show rib bgp \| status"`), `check_rfc2545_neighbor_flip.go` (`checkRFC2545NeighborConditionFlip` sends `show rib bgp \| advertised`), `check_srv6_resolvability.go` (`checkSRv6ResolvabilityFRR`); `git grep -E '\| (received\|advertised\|sent-received\|best\|status) \| limit '` = 0 `show rib` hits; 3 Docker interop scenarios passed on `claude` at `8ddfc7d5e3` |
| AC-2 | No-scope lines name explicit scope (`\| sent-received` / `\| candidates`) where default changed | `names.go` (`zeShowBGPRIB`), `check_extras.go`, `check_special.go`, `plugin_adj_rib_in_filtered.go`, `plugin_fixture_13_rib.go`, `plugin_fixture_15_show.go`; `git grep '"show rib \| limit protocol bgp"' internal/test/fixture/` matches only `constants.go` (`cmdShowBGPRIB`, used solely by `scope-default` test in `plugin_fixture_13_rib.go`) |
| AC-3 | Fixture lines dispatch canonical `show rib \| limit protocol bgp ...` or `show rib rpf ...` | `git grep -n 'show rib \| limit protocol' internal/test/fixture/` confirms canonical plugin dispatches across all converted fixtures; `git grep -n 'show rib bgp' internal/test/fixture/` matches only CLI/SSH-invoked fixtures (`ze cli -c`) and completion/display tests; 14 Linux-only `test/plugin/*.ci` + QEMU `rpki-revalidate-selected-route.ci` + 80/80 stress-repro passed |
| AC-4 | BMP fixture driver polls `show rib \| limit protocol bmp \| limit peer <key>` | `internal/test/fixture/plugin_fixture_04_bmp.go` (`bmpIngestStreams04`, `bmpIngestTwoOctet04`, and `bmpIngest04` keeping `show bmp \| rib`); `test/plugin/bmp-lg-ingest.ci` |
| AC-5 | Catalog fixture asserts `show rib` and `show rib rpf` declarations on both daemon and client surfaces | `internal/test/fixture/plugin_fixture_command_catalog.go` (`catalogCommandRib`, `catalogCommandRibRPF`, `catalogCheckExactPathWins` checks `shapeTab`, 14 columns, `catalogAddressFieldsRib`, `bgp` provider `received` op, `shapeDoc`, `catalogRibRPFColumns`, `catalogAddressFieldsRibRPF`, empty RPF filter floor) |
| AC-6 | Plugin grants cover canonical lines, name no deleted path or sugar, no wider than before | `git grep -n 'cli:show bgp rib' internal/le internal/test internal/chaos` = 0 hits; `git grep -n 'cli:show rib'` returns `helper.go` (`runRPKIObserver`: `cli:show rib \| limit protocol bgp`), `plugin_narrow_grant_corpus.go` (`redistExplicitSourceGrantDriver`: `cli:show rib \| limit protocol bgp`), `plugin_fixture_06.go` (`fixture06Registration`: `cli:show rib`, pre-existing) |
| AC-7 | Chaos `CheckLiveRIB` runs `show rib \| limit protocol bgp \| status` and names it in violations | `internal/chaos/inprocess/state_checker.go` (`StateChecker.CheckLiveRIB` calls `r.ExecuteCommand("show rib \| limit protocol bgp \| status")` and names it in both violation messages); called by `runner.go` |
| AC-8 | Demo validators, site lab steps, and browser test use `show rib bgp ...` | `validate_runtime.go` (`validateRIBFIB`: `show rib bgp \| best \| no-more`), `validate_rpki.go` (`showAdjRIBIn`) + `scenarios_routing.go` (`requireRPKITransit`, `requireIRRState`: `show rib bgp \| adj-rib-in \| json \| no-more`), `homebody.go` (`homeTemplate`: `show rib bgp \| received`, `\| advertised`), `router_lab_test.go` (`TestHomepageRouterLabStartsOnClick`) |
| AC-9 | `TestGRRetentionBIRDReplaysTheLabRecording` projects both recorded argvs and Spec 5 rows | `internal/le/interoplab/bgp/check_gr_retention_bird_test.go` (`projectGRRetentionPeerDetail` asserts 3 peer, 3 rib-status, 3 received queries; `projectGRRetentionReceivedLine` moves non-core keys under `attributes` and prepends `limit protocol bgp`) |
| AC-10 | `liveCommands`, synthetic test fixes/literals, and comments updated | `selftest.go` (`liveCommands`: `"show rib bgp"`), `render_test.go`, `command_surfaces_test.go`, `usage.go` (`usageMarkers`), `catalogfields_test.go`, `stress.go` (`stressReach`), `netns_child_test.go`, `acct_command_test.go` |
| AC-11 | `git grep 'show bgp rib'` / `'show-bgp-rib'` returns only permitted D-3/AC-9 survivors | `git grep -l 'show bgp rib' internal/le internal/test internal/chaos` -> 8 files: `check_gr_retention_bird_test.go`, `bgp-gr-retention-bird-*.jsonl`, 5 `published-*` captures, `incident-pipe-chain.md`; `git grep -l 'show-bgp-rib'` -> 2 `published-*` captures |
| AC-12 | Narrow-grant fixture proves BGP line accepted and static line refused | `internal/test/fixture/plugin_narrow_grant_corpus.go` (`redistExplicitSourceGrantDriver` declares `cli:show rib \| limit protocol bgp`; `redistExplicitSourceGrantServes` dispatches `show rib \| limit protocol bgp \| sent-received \| count` and asserts refusal of `show rib \| limit protocol static \| count` via `busExpectCLIUndeclared`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Fixture dispatching `show rib \| limit protocol bgp \| received \| count` (`plugin16PipeFirstLast`) | `test/plugin/test-pipe-first-last.ci` | Yes (read full file: starts `ze-peer` injecting 5 routes with `option=linger:value=true` and `le test fixture plugin/test-pipe-first-last`, exercises `first 3`, `last 2`, and `count`) |
| BMP fixture driver polling `show rib \| limit protocol bmp \| limit peer <key>` (`bmpIngest04`, `bmpIngestStreams04`, `bmpIngestTwoOctet04`) | `test/plugin/bmp-lg-ingest.ci` | Yes (read full file: starts `ze --plugin ze.bgp-bmp` + `le test fixture plugin/bmp-lg-ingest $PORT2`, asserts all 3 PASS lines) |
| Narrow-grant fixture proving `cli:show rib \| limit protocol bgp` admits BGP and refuses static (`redistExplicitSourceGrantDriver`) | `test/plugin/redistribute-explicit-attach-kept.ci` | Yes (read full file: starts `ze-peer` + `ze` with external `le test fixture plugin/redistribute-explicit-source-grant`, asserts `EXPLICIT-SOURCE-GRANT` and exit 0) |
| Command catalog fixture checking `show rib` and `show rib rpf` declarations (`commandCatalogPluginShape`) | `test/plugin/command-catalog-plugin-shape.ci` | Yes (read full file: invokes `le test fixture plugin/command-catalog-plugin-shape $PORT`, asserts `OK` and exit 0) |
| Chaos harness settle check (`StateChecker.CheckLiveRIB`) | `internal/chaos/inprocess/runner.go` (`state_checker_test.go`, `runner_test.go`) | Yes (read `StateChecker.CheckLiveRIB` in `state_checker.go` and verified `runner.go` calls `stateChecker.CheckLiveRIB(reactor)`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Shared commit `e78b5dc8b7` landed children 4, 5, 6, 11, 12, 13, and 14 together (`git show --stat e78b5dc8b7`) |
| A-2 | confirmed | `bgp` provider declares all used views/keys (`internal/component/bgp/plugins/cmd/rib/show_rib_provider.go`) and `show rib rpf` keeps `family <f> address <a>` (`internal/component/sysrib/show_rib_rpf_grammar_test.go`); verified by functional and interop passes |
| A-3 | confirmed | `redistExplicitSourceGrantDriver` holds `cli:show rib \| limit protocol bgp` (`plugin_narrow_grant_corpus.go`), `show rib \| limit protocol bgp \| sent-received \| count` succeeds, and `show rib \| limit protocol static \| count` is refused (`redistExplicitSourceGrantServes`) |
| A-4 | confirmed | `runRPKIObserver` (`internal/le/interoplab/bgp/helper.go`) declares `{Message: "cli:show rib \| limit protocol bgp"}` and `observeRPKI` dispatches `"show rib \| limit protocol bgp \| adj-rib-in"` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| 1-5, 7-9, 11-15. Feature/config/CLI/API/plugin/wire/SDK/RFC/comparison/architecture/metadata/metrics/inventory (No) | Tooling, fixture, chaos, and test-only senders (`git show --name-only e78b5dc8b7 -- internal/le internal/test internal/chaos`); CLI/guide/catalogue docs belong to child 4 and landed in `e78b5dc8b7` | Yes |
| 6. Site home page lab steps (`internal/le/site/homebody.go`) | Read `homeTemplate` (`homebody.go`) and `TestHomepageRouterLabStartsOnClick` (`router_lab_test.go`): updated to `show rib bgp \| received` and `show rib bgp \| advertised` | Yes |
| 10. Test infrastructure (No harness behavior change) | `e78b5dc8b7` converted command literals, grants, and replay projection only; no runner/harness contract changed (`d0299bcd5d` fixed `cmd_mcp_calls.go` JSON array decoding under `show-rib-5-bgp-rib`) | Yes |
| 16 & 17. Existing doc source anchors & examples (`./bin/le-show-rib/le doc check all`, `git grep 'show bgp rib' docs/`) | `doc check all` verified 7012 source anchors and 3189 digest anchors with 0 broken links; `git grep -n 'show bgp rib' docs/` returns only the 7 historical `## Design decisions` rows (child 4 AC-10 survivors) | Yes |
