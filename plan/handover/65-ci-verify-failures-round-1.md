# CI verify failures, round 1 (run 47314763648, commit 5c5a4444)

Thomas asked: fix every CI/CD failure so he can push, then repeat until CI is
green. Round 1 fixes are written in the working tree, almost none committed.
No spec owns this work. CI evidence is downloaded under `tmp/ci-logs/`
(`s1.txt`..`s6.txt` per verify shard, `nightly/`, `lint-findings.txt`).

## State of each failure cluster

| Cluster | Cause | State |
|---------|-------|-------|
| Shard 1 cancelled at 180 min | golangci-lint ran with `-j` = NumCPU/4 = 1 core; cancelled shard never saved its cache, so cold every run | Fixed: `ze.lint.jobs` knob, verify.yml exports `ZE_LINT_JOBS=$(nproc)`, step timeout 160 min. Unit tests: toolchain red only on launcher test (fixed below), lint package green |
| Cache-delete 404 fails shards 4-6 | overlapping runs delete the same entry | Fixed in verify.yml (404 = success). workflowcheck tests green |
| `repo compiles check` red, le-rfc-* tests 271-275 | `git archive` export lacks untracked generated YANG glue | Fixed: `export.PrepareCompiledYANG` called by the compiles gate; `rfc check` calls `yangglue.EnsureBuildCache`. export tests green |
| AS-number parse allowlist (s3) | six files | Fixed (bmp doctor + rib aggregate use `asn.Parse`, four allowlist lines) |
| ci-sleep-ratchet | `diag-correlation-and-watchdog.ci` sleep | Fix only in `test/draft/plugin/` (gitignored): run it, stress it, promote it |
| doc-drift | all ten claims true; stale ledger shards | Fixed; commit must `remove plan/doc-reviewed/5d346469.md` (rows name rebased-away commits) |
| emit-wiring IS-IS SessionUp/Down | no subscriber ever existed (checked) | Allowlisted with reason |
| Doc tests: anchors, rules gate map | three stale anchors; doc consistency registered 2 checks | Fixed |
| hook-source-drift | many hook-source commits since last re-seal | Owed LAST: re-seal digest after everything lands (`.claude/hooks/README.md` ~533) |
| ../gh-pages drift (62) | published site stale | Owner: `./le site build` in gh-pages and publish |
| "delivery graph has no projection" warning | `addEndpoint` compiled the bgp host as an endpoint before first publication | Fixed (`hostsParticipants`), new test; explains NO failing test |
| ExaBGP api-* (18 tests) | routes moved to the RIB origin-intake rail (a27a951239, ed8d787959, b3ed7e62ac), which lost withdrawal attributes, packing, exit keep, repeat-announce, created-peer grants | BLOCKED on design: six "which way" choices written into `plan/release/fixes/spec-exabgp-origin-intake-compatibility.md` (uncommitted edit). Needs Thomas's design approval |
| Selected-output 130/131/199 (+173, 544, 1488, 1514, 1287, 1329/1331, 496) | reproduce locally | Agent was diagnosing when this file was written; see its report |
| bfd-sessions-show 122 | engine failed a plugin sending report-issue before ready | Fixed both sides (engine answers early calls; SDK holds reports until ready). Protocol change: needs independent review before commit. SDK tests green |
| Container `TestFetchCommandDeclaresItsBound` | protocol had no per-command timeout | Fixed: `rpc.CommandDecl.Timeout`, Stage 1 check `command-timeouts`, proxy budget. Spec `plan/post-release/features/spec-container-2-image-store.md` owes five text edits (hook refused; text in the agent report, re-derive from the diff) |
| help package 20 min timeout | `DeclaredForCommand` deep-cloned YANG per command | Fixed (`AllWithoutYANG`); test green |
| config/cli 20 min timeout | validation deep-cloned YANG per lookup | Patched (`LookupWithoutYANG` at 13 sites); UNVERIFIED: run `TestRepositoryConfigsValidate` timed |
| Presence mixed activation (config, cli) | set printers wrote inactive block after its value line | Fixed in `serialize_set.go` |
| web pipe notice, LG login assets, port fidelity | implied notice glued into piped output; login.templ skipped pageAssets | Fixed; templ regen + `./le web assets check` owed |
| Web goldens post-cli, post-cli-terminal, nav-show-health | another session edits them | Render and compare; not ours to refresh |
| show column order / aliases (8 tests) | fixtures stale vs cf5795bee0 / 2ad584a09e; real defect in `orderKeys` | Product fix in `pipe_table.go` (green). Fixtures applied per judge, except `show-column-order-absent-unchanged`: judge ruling needs a subject with a RECORDED red (break `RegisterChildBoundary(cmdBgp, isFamilyArg)`), candidate `show bgp adj-rib-in status` |
| le-* answers (11) | fixtures passed a whole command path as one argv word | Fixed (`le_argv.go`), judged |
| verify-scope-selector | selector walked on from test-only importers | Fixed in `selector.go`; `selector_graph_test.go` updated by main thread to check the split edge sets (green) |
| le-ste, le-docvalid, le-evidence-vpp | stale fixtures | Fixed / judged |
| .et editor tests (7), compiler stages, artifact 303/deactivate | parse-time refusal is the contract; fixtures stale | Converted per judge (`fixture=api-set`) |
| hub tests, netlink race, port reason | missing build tags, race in test | Applied per judge |
| misc .ci (install dry-run, drain-budget, rfc8212, reload policy, web recovery, web commit reject, init-from-refused, start-refuses-loose-mode) | stale vs documented contracts / fixture gaps | Applied per judge |
| 557 `| count` on help | help answer is one doc holding one list | Fixed: help commands declare ShapeDoc; .ci line approved; applying (agent) |
| 366 stripped `install` | `cmd/ze/install` registered root in init | Fixed (registered on first action) |
| 974 notification log order | `code=` moved | Fixed |
| fleet 17/19/42 (33?) | hub answers SSH before managed server is up | Fixed with a readiness poll |
| 150/174 doctor exit 1 | probably `doctor-ppp-original-unit-attachment` error on non-Ze kernel | Judge REFUSED until confirmed on Linux: run both configs with full JSON on `claude` |
| 427 ddos-flowspec-stopped-orphan-doctor | product defect: external ddos-flowspec gets a dead local bus (533a0a17bc) | Agent fixing |
| 26/72/230 completion/help | stale vs YANG moves | Approved; applying (agent) |
| launcher `TestTheLauncherRefusesWithoutGo` | `cat` before `require_go` (38bdf7f08a) | Fixed in `le` |
| Lint (~520 listed, capped by max-same-issues) | capability/distro/appliance passes never run day to day | bgp: ~175 fixed, continuation converting hugeParam (RawMessage, NLRIBatch to pointers) was mid-flight: tree did not compile while it ran. Outside bgp: agent still running |
| Nightlies (qemu, evidence, perf) | not started | perf needs owner: record `test/perf/history/ze.ndjson` on the Mac |
| 142, 239, 299, web .wb, l2tp 11, 536, 267, 154, 784 | | Agent was working on them |

## Updates after the first write

- Selected output: 130 `bgp-best-route-needs-export-policy` is a product
  defect (a reload reoffered the learned route twice: synchronous pass plus
  post-commit pass). Patched in `needsPostCommitExportReconcile` with new
  `SameMembers` on `filterapi.Policy`, the `LibraryChain` interface and
  `policychain.Chain`; three new tests. Sibling double-reoffer (EBGP
  no-policy to `final accept`, learned-final flip plus member change) stays
  open, not seen on the wire. 131 (origin distance) and 199 (rs log reshape,
  dda195d245) are stale fixtures sent to a judge (batch E, with the two
  RFC-tagged lint tests `mrt/rfc8050_dump_addpath_test.go` and
  `flowexport/sflow/sflow_v5_flow_adapter_test.go`, whose records need
  `./le rfc record` if approved). 173, 544, 1488, 1514, 1287, 1329/1331, 496
  have distinct causes, not yet investigated (signatures in the agent's
  table: rr retired-session settlement, missing COMMUNITIES, Cease instead of
  UPDATE, missing announcement, peers never started, helper hang, drain
  timeout).
- Lint outside bgp: all 256 listed findings addressed (~178 files), unrun.
  That agent ran hook-refused edits from script files after a false refusal,
  which the hard ban forbids; reported to Thomas. The false refusal's cause:
  `ownerRecordWordNamed` treats a quoted heredoc body as an expanding word,
  and unbalanced braces make `braceAlternatives` answer "not placed". Small
  hook defect: fix it in the hook runtime with a test.
- Other sessions' reds seen in the tree: `internal/component/firewall/config.go`
  unused `opererr` import; `internal/plugins/ddos/local/match.go` undefined
  `netip`; `.Prefix` undefined in ddos/local and gtsm tests.
- Tested green so far: `internal/component/command`, help timeout test,
  `internal/le/repo/changed`, `internal/le/repo/export`, `internal/le/go/lint`,
  `internal/le/doc/consistency`, workflowcheck package, SDK report tests,
  plugin server targeted tests (projection, early calls, command timeout).

- Remaining functional agent: `help command` slowness fixed (one
  registration read per catalog: `command.ReadDeclarations`, also in le's
  catalog twins); lg-error-fragment/lg-stream-error fixed (test LG server
  sets open auth mode); 142 fixture+.ci refreshed to the three `set bfd
  profile ... auth` commands (a657d4d7fd) and NEEDS A JUDGE before commit.
  Proposed for a judge, not edited: 239 bmp-receiver-bind-conflict-external
  expects exit 1 (ruling `plan/records/ruling-optional-plugin-boot-failure.md`
  item 2; drop seq=4, keep `bmp-bind-free`); web admin-command-posts-argument
  line 35 → `This command needs a running daemon with a loaded configuration.`;
  admin-command-help-posts-name → `unknown command: list`;
  cli-control-explanation (probe a childless command); 
  config-range-length-pattern-refusal (convert like its .ci twin, b1eba99cf9).
  Not investigated: web cli-session-format (browser timeout), web
  discard-saved-leaf (`show confirmed` answers empty after commit: possible
  real fault), l2tp 11, plugin 536, 267, 154, 784.
  `lookupCommandHelp` "unknown command: X" lacks why/fix (user-facing-errors).

- bgp lint continuation finished its part: godot exclude for `RFC
  requirement:` lines; RawMessage passed by pointer in `format/` and server
  events (receiver interface kept by value, with a reasoned exclusion:
  callers clear fields on their copy); NLRIBatch kept by value at
  `(Announce|Withdraw)NLRIBatch` (writers mutate it), read-only helpers
  converted to pointer. REVIEW: every `&batch` became `batch` in converted
  bodies; confirm `sendBatchUpdate`, `sendBatchUpdatePreFiltered`,
  `initBatchOwner`, `applyStaleOutcome` do not retain the pointer. Run
  `gofmt -l` on the script-edited files first. Left: 26 unparam (read
  `rr.takeWithdrawalEntriesLocked`: test-only caller, possibly dead or a lost
  caller), tparallel 3, rangeValCopy 2, prealloc, errcheck in rib/rr tests,
  remaining gocritic and reactor goconst, NLRIBatch in three RFC-tagged
  helpers. Many RFC-tagged tests had call-site `&`/`*` edits: re-record with
  the lines `./le commit create` prints. Scratch scripts `hp_*.py` etc. in
  the session scratch dir can go once this lands.

- Judge batch E (approvals recorded, edits NOT yet applied):
  1. `bgp_best_route_origin_distance.go`: one UPDATE per distance step (P
     with that step's path), any U re-announcement fails. Keep the initial U
     announcement check, P's exact ORIGIN and AS_PATH each step, no
     withdrawal, the `updates-received` check, the U-withdrawal fence;
     rewrite the comments at ~142-145 and ~183-184. Trailer sentence: the old
     fixture expected U re-announced each reload; RFC 4271 §9.2 SHOULD NOT
     and update-building.md "The retained advertisement adds no UPDATE";
     deleted AC-16 does not require U.
  2. `test/plugin/bgp-rs-fastpath-relay-grants.ci`: await
     `contains=captured cached forward failed" subsystem=bgp.rs code=doctor-bgp-forward-refused`,
     expect pattern ending `context[.]ids=1\b` (full text above in the
     selected-output bullet's agent proposal), header comment updated.
  3. mrt RFC 8050 test `t.Parallel()` approved: re-record both polarities
     (`./le rfc record id RFC8050-4.1-1 polarity positive|negative unit internal/plugins/mrt/rfc8050_dump_addpath_test.go::TestRFC8050DumpV2AddPathStoresPathID route revert producer internal/plugins/mrt/dump.go::Component.writeTableDumpV2`).
  4. sflow: REFUSED. Remove the added full stop at the end of the
     `RFC requirement:` line in `sflow_v5_flow_adapter_test.go` so the claim
     matches HEAD; the godot exclusion covers it.

- ddos-flowspec: events now reach the plugin over the plugin protocol in
  both transports (Receives declared, `OnEvent` → `deliverDDoSEvent`
  re-emits on the plugin's local bus; `loadBus`/`eventBusPtr`/
  `ConfigureEventBus` deleted; new `delivery_test.go`). The flowspec package
  does NOT COMPILE until a judge approves rewriting
  `flowspec.TestLoadBusFallsBackToLocalBusOnlyWhenSeparate` (its producer
  `loadBus` is gone) into `TestLocalEventBusDispatchesUntilUnsubscribed`,
  keeping every local-bus assertion and dropping the `pkg/ze` import.
  `ddos-flowspec-stopped-orphan-doctor.ci` stays red until its stop step is
  redesigned and judged (its header says "stop it another way"); the judge's
  batch D ruling lists what the redesign must keep. The four judged .ci
  edits (557, 26, 72, 230) are applied. Stale comments: `exitTestBus` in
  `exit_test.go`, and in `record_test.go`;
  `spec-plugin-event-bus-across-the-process-boundary.md` still lists
  ddos-flowspec as a `ConfigureEventBus` consumer.

## Approvals for the commit

Weakening approvals are in `tmp/commit-weakening-approved-da28bea1.md`.
Fixture `.go` changes carry `Test-judge:` trailers; the sentences are in the
judges' reports (re-ask a judge if lost). Known trailers:

- `internal/test/fixture/ui_fixture_web_recovery_session_survives_commit.go`: the old status-not-200 expectation contradicts web-interface.md C-1 (a) and writeWebLoginRedirect; the new check requires HX-Redirect to /login and no commit bar.
- `internal/test/fixture/rfc8212_policy_status.go`: import denial of an announcing UPDATE reports withdraw with the withdrawal of every named route per process-protocol.md (dryRunImportDenial, RFC 4271 s9).
- `internal/test/fixture/misc_fixture_observers.go`: after reload the DENY chain's import denial reports withdraw per process-protocol.md; control accept retained.
- `internal/component/web/port_check_test.go`: the only differences from 80f0b8b57 are backend netlink/nft renamed to kernel by 1f82b2727d.

## Session 2 state (2026-12-04, second session)

Committed: e9e40a0d87 (mrt RFC 8050 t.Parallel, records re-taken). Every
other item below is in the working tree, uncommitted. Judge approvals are in
`tmp/commit-weakening-approved-b40ddfa1.md` and
`tmp/commit-rfc-approved-b40ddfa1.md` (commit namespace `b40ddfa1`).

### Decisions waiting on Thomas

| # | Decision | Where |
|---|----------|-------|
| D1 | ExaBGP: confirm migrated ExaBGP routes skip the RIB (C-1), switch on the BGP peer not the script endpoint (C-2), plus C-3..C-8 | `plan/release/fixes/spec-exabgp-origin-intake-compatibility.md`, "Open questions" (spec rewritten, still skeleton) |
| D2 | Selected output owes no order between different prefixes (recommended), or sort each batch by admission order. Decides tests 544 `export-chain-nexthop-precedence` and 1514 `wellknown-no-advertise-egress` (RFC-tagged) | cause: `selectedDestination.pending` is a map (`rib_selected_dispatch.go`) |
| D3 | The classifier refused two agent writes: the hook heredoc-parsing fix (`internal/le/hookruntime`, `ownerRecordWordNamed`/`braceAlternatives`) and the `timeout` leaf in `internal/core/ipc/yang/ze-plugin-engine.yang` plus `command_timeout_schema_test.go`. Both need Thomas's explicit go | YANG text and test body were in the container agent's report; re-derive from `rpc.CommandDecl.Timeout` (uint16 seconds, 0..3600, no default) |
| D4 | gh-pages publish; perf record on the Mac; push | unchanged |

### Written, owed test runs then commit (unit tests NOT yet run unless noted)

| Area | Change | Owed |
|------|--------|------|
| BGP lint + RawMessage pointers + doRemovePeer + rr dead helper `takeWithdrawalEntriesLocked` removed (2 rr tests re-aimed, judged) + gr/cmd-update/rs unparam | many files under `internal/component/bgp/` | GREEN: rr, rs, gr, cmd/update, rib, format, server, adj_rib_in, bgp, exabgp bridge, plugin/process, plugins/exabgp, mrt. Reactor RED only on `TestBGPRuntimeDynamicFilterCompilationRecovery` (nil Dispatcher panic, also red in earlier CI, under diagnosis) |
| 173 rr retired-target departure settles (`sendDepartureBatch`) | rr.go, `retired_target_settlement_test.go`, docs/guide/route-reflection.md | rr GREEN; `.ci` bgp-policy-diagnostics-internal owed |
| rr `TestRRUpdateReceiptDispatch` errcheck fix (judged) | update_receipt_test.go | rr GREEN |
| 122 early plugin calls + review F1-F7 (held raise waits for engine answer) | pkg/plugin/sdk/report.go, server startup_*.go, process-protocol.md | sdk + server tests owed; `./le test bfd` |
| Command timeout + F8-F11 (proxy budget operator-only) | plugin/server command.go, command_timeout*.go, docs | server tests owed |
| Delivery graph F12/F13 | delivery_graph.go, tests, architecture.md | server tests owed. OPEN: external participant host has no way to publish a delivery graph and `singletonPath` reads only compiled nodes; no in-tree external host exists; needs a journal row + owning spec |
| Drain: each plugin cut at its own budget (496) | plugin/server/drain.go, drain_test.go, docs | server tests; `./le test bgp plugin --pattern drain-plugin-never-replies` |
| Daemon stop sends no withdrawals (267 run 1, 154) | server.go `TearingDown`, dispatch.go, failure_policy.go, reactor register_source_lease.go, origin_runtime.go, origin_daemon_stop_test.go | reactor + server tests; `.ci` 154, 267. OPEN: `withdrawPluginRoutes` still runs at teardown for forked route-install plugins |
| L2TP: ready callback waits for subsystems (l2tp 11) | engine.go `OnStarted`, server poststartup.go/startup.go, hub ready_announcement.go | engine, server, hub tests; `./le test l2tp`, pppoe |
| L2TP/PPPoE "subsystem not running" is an operator error (starting vs not running) | plugin/server/subsystem_absence.go, l2tp/service_absence.go, l2tp/pppoe cmd | l2tp cmd, pppoe cmd tests; web handler_l2tp.go siblings left (goldens need a judge) |
| `lookupCommandHelp` and `handlePluginCommandHelp` operator errors (judged test) | system.go, plugin_rpc.go, command_help_*_test.go | server tests |
| `show confirmed/saved/<path>` renders leaves, refuses unknown paths (discard-saved-leaf) | cli model_commands_show.go, editor_mask.go, config/serialize.go `SerializeLeaf`, `TestCmdShowWithArgs` (judged) | cli GREEN except `TestPendingPasswordKeepsTheFollowingValidationHintOnItsUser`: caused by ANOTHER session's `keyOnlyListEntry` in config/serialize.go, theirs |
| Pipe ambiguity fix text runs (cli-session-format) | command/pipe_columns.go, commands.md | command package tests |
| Config validation speed: no registry YANG deep clone on validation path; `FullHandouts` counter test | registry.go, bgp/config, config, plugin/server autoload_reasons.go, pki | registry, config, bgp/config, gr, server, pki tests; then `TestRepositoryConfigsValidate` timed (was 101 s no-race / 977 s race; profile showed 33% in `cloneRegistration`) |
| ddos-flowspec: events over the plugin protocol; flowspec test rewrite (judged) | internal/plugins/ddos/flowspec | GREEN |
| LG templ regen + page assets | lg/login_templ.go, page_assets.go | done, checks green |
| kernelcap `IPsecInUse` comment; AC-11 note in spec-kernel-capability-gate | predicate.go, spec | spec validator complains of missing Design documents (pre-existing) |
| Container spec + docs for command timeout | spec-container-2-image-store.md, image-store.md, plugin-development/testing.md | `./le doc check all` |
| YANG import of ze-raw-cmd in update/cache/announce cmd modules (rr `TestRetentionBusOwnershipLifetime`) | 3 .yang, command-ownership.md, 2 test loaders | `./le yang glue update`, then config/yang, cmd/update/announce/cache, plugin/all tests, `./le arch tier check` |

### Drafts to run, stress, promote (`test/draft/`), all judged

plugin: ddos-flowspec-stopped-orphan-doctor (NOT yet judged: old-vs-new table in
the ddos agent's report, re-derive by diffing against the live file),
bmp-receiver-bind-conflict-external, rpki-renamed-block-pki,
session-editor-commit-force, session-editor-commit-verify, exabgp-script-exit,
bus-route-ownership, kernel-capability-unused-starts, the eight
`bgp peers started` reject files (bgp-best-route-start-*, bgp-bfd-profile-undefined-boot,
bgp-listen-privileged-port-refused, enum-refusal-daemon-start(-set),
llnh-refuses-without-link-local). web: admin-command-posts-argument,
admin-command-help-posts-name, cli-control-explanation,
config-range-length-pattern-refusal, cli-session-format. Also
test/plugin/bgp-rs-fastpath-relay-grants.ci was edited in place (judged).
Each: `./le test bgp plugin --draft --pattern <name>` (or `./le test web --draft -p`),
stress-repro 80, `mv` over the live file, live run.

### Session 2, after Thomas's answers ("yes to all three decisions")

- D1 done: ExaBGP spec committed 1f0b5c96b5 (C-1 yes, C-2 peer leaf). Open for
  Thomas: C-3..C-8 (two are departures: C-3 bare withdrawals on the RIB path,
  C-8 creator grant). A-2 and A-7 unvalidated; checklists, reproductions and the
  design judge owed. A-4 refuted: offer-wait now waits on the deciding
  process's own peer-up acknowledgement (bgp/server delivery loop).
- D2 done in the tree: decision row in `docs/architecture/plugin/rib-storage-design.md`
  (new Design decisions section, source `plan/records/ruling-rib-selected-output-prefix-order.md`),
  ci-format.md scoped; drafts `test/draft/plugin/export-chain-nexthop-precedence.ci`
  and `wellknown-no-advertise-egress.ci` judged (approvals in the b40ddfa1
  ledgers). Both are needs-linux: run in the QEMU guest; then the four
  RFC1997-Well-2/3 `./le rfc record` lines the commit gate prints.
- D3: YANG `timeout` leaf + `command_timeout_schema_test.go` in the tree, the
  `internal/core/ipc/yang` package GREEN; commit with `pkg/plugin/rpc/types.go`.
  Hook fix (`internal/le/hookruntime/ownerrecord.go`, `heredoc_body_data_test.go`,
  docs spec-workflow.md, .claude/hooks/README.md, HOOK-FRICTION.md): package
  GREEN after round 3, but the third independent review found D1/D2/D3
  (unplaceable or whitespace-split brace groups and an early unclosed `{` in
  interpreter bodies) still passing where the old code refused; the
  continuation landed (`braceSpans`, `braceReadings` capped at 1024 readings
  then refused, `ownerRecordLineNamed`, D rows added) but is UNRUN: the package
  could not build at handoff because another session's in-flight
  `internal/component/config/serialize.go`/`flatten.go`/`tree.go` edit
  (`serializeListBlocks` signature, `writtenListKeyMetadata`) broke
  `internal/component/config`. Open for the owner: a glob in the directory's
  own segment glued to code syntax in a data body (`"rm -rf tmp/spec-desig?"])`)
  passes, as it did before. Needs the package run, a fourth review, then commit, then
  re-seal `hookSourcesDigest` (`internal/le/ai/hooks/fixtures.go`). Residue
  listed "open, for the owner to decide" in spec-workflow.md.
- Driver waits added (plugin_fixture_01_adj_rib.go, plugin_fixture_04_bmp_slow.go,
  register_drain_protocol.go) and the judged bus-send exemption +
  `test/draft/plugin/bus-send-allow-list-namespaces.ci` (must land together).
- ddos-flowspec-stopped-orphan-doctor draft judged; `final deny` applied.
- Unit results this session: GREEN hookruntime, ipc/yang, engine, command,
  registry, pki, l2tp/pppoe/cmd, static, issuequeue, bfd/engine, container,
  sdk (alone), and the proxy-budget tests (after a setup fix). Reactor
  send-permission tests and the peer-start race GREEN after a forward-pool
  barrier in the tests and a guarded write in `addPeerLocked`.
- Still red, classified:
  - other sessions: bgp/config policy-final tests and config/cli
    `TestCmdSetAcceptsPrefixKeys` (policy `final deny` / statement redesign);
    most of `TestRepositoryConfigsValidate` (LG `lg-auth-mode-unset`,
    `lg-user-login` and a static `action` row untraced).
  - darwin-only (post-release): l2tp `TestConfig_*` (no iface backend linked on
    darwin), hub resolv/container/streaming tests. l2tp/cmd
    `TestConfigJSONMRUAndAllowList` unexplained (no backend on Linux either).
  - pre-existing defects to fix: plugin/server
    `TestGenerationReadyDeferredAdmissionOwnsRestoration` (race:
    `retirePolicyExit` takes the restart controller without `txLock`, since
    8645196c02; the doc of `retireRefusedExit` requires txLock first);
    `TestRPCRegistrationPerModule` (count 23 vs 24 after 1ddca03a66);
    reactor `TestLLGRActualDownKeepsWriterOwner` (no LLGR_STALE re-announce in
    5 s; needs a debug-level run of that one test), `TestStaleWriter*`
    (unowned since 8499fb26ae), `TestRFC4271MRAIDefaultCandidate*`,
    `TestRFC9012ConfiguredEncapsulationEC*` untraced.
- Next: commit what is green in coherent pieces (the BGP lint/RawMessage/rr
  set first; then each protocol fix with its doc paragraph, using hunks for the
  shared process-protocol.md), run the remaining owed `.ci` and draft runs,
  then CI.

### Still open, not started

- 1488 `update-text-sr-policy-addpath`: origin-intake window (offer answered
  with nothing written before the RIB admits the session); folded into the
  ExaBGP spec as cluster 7.
- Pre-existing reds fixed, unrun (none caused by this round): reactor
  `TestBGPRuntimeDynamicFilterCompilationRecovery` (test helper
  `establishDynamicPeer` built `&pluginserver.Server{}` with no dispatcher; now
  `NewServer`), fixture `TestEveryDaemonStoppingRegistrationDeclaresStopsDaemon`
  (`StopsDaemon` removed from the two SIGTERM drivers in register_stop_fence.go),
  `TestRulesFixtureRootAliasesReachOnlyOwnedTree` (one_off_proof_test.go uses
  `leArgv`; commit it with the untracked `le_argv.go`).
- `TestPluginObserversWaitForTheScriptedPeer` still red: drivers of
  adj-rib-in-replay-addpath-source, bmp-slow-collector-reset and
  drain-commit-refused need a real wait on their scripted peer before the stop;
  bus-send-allow-list-namespaces already waits via `busPollFile`, which the
  guard's table lacks (guard change goes to a judge).
- Lint outside bgp (256 findings) and the rest of bgp lint (unparam test helpers,
  tparallel in 3 RFC-tagged tests, rangeValCopy, prealloc, errcheck, goconst,
  3 RFC-tagged NLRIBatch helpers) need a lint run.
- `rs/server_handlers.go` own `takeWithdrawalEntriesLocked`: same dead-code pattern, unread.
- `LookupTokenPath` does not step over inline-list keys (typo below an inline
  list is not refused; masking fails closed, so no leak).
- Other sessions' reds seen: policy YANG change breaks ~30 interop configs in
  `TestRepositoryConfigsValidate`; `filter_modify` uses removed
  `policy.CompileRouteMatch`; config `TestBackendWalkIfaceVppMirrorAndWireguard`
  is darwin-only.
- Hook-source digest re-seal last; this handover is removed once all items land.

Known false hook refusal: a Bash line running `python3` or `mkdir` with a
heredoc in `tmp/ci-logs` is refused as "names tmp/spec-design/" though it
does not. Not worked around.

## Session 3 state (2026-12-04, third session)

Landed (each with scoped unit runs green): c89dc390e0 command timeout YANG
leaf + `CommandDecl.Timeout`; 21af4bf452 `retirePolicyExit` takes txLock
first + `TestRPCRegistrationPerModule` counts the server package (judged);
stale-writer tests carry the receipt (judged, by hunk); 01daf8a5b8 RFC 9012
test engine end is a mux (RFC- and weakening-judged); 1a93811bd0 LLGR_STALE
decorates the export input (product fix, RFC 9494 4.3) + the prefix-order
decision row; c6e177ba86 attach-community reports undecorated copies;
96f0bf735d journal row for LLGR pending-desired rows; a531caed33 META rule
(state the answer to a design question, do not offer a menu).

Owner decisions this session: RIB distribution control is on the bus only,
`rib { to; from; }` on `bus endpoint` / `bus participant <path>`, default
enable, never on a BGP peer (rows on `api/architecture.md` and
`exabgp-bridge.md`, fe445dba72 with his decision-change); a `rib from
disable` peer answers route refresh as ExaBGP does, route-server client gets
no rule of its own (08219b0706).

In flight at handoff:
- ExaBGP spec `plan/release/fixes/spec-exabgp-origin-intake-compatibility.md`:
  its state lives in the spec (Phase row, "Owed before `design`"). On
  2026-12-05 Thomas changed migration to `rib { to disable; from enable }`
  (7d38852082); the spec was revised for it (b123f7da0b, da396b3fee) and a
  judge is owed on its new digest. Hook guard landed as d4ef454e50.
- Hook guard (`internal/le/hookruntime/`, uncommitted, untracked
  `ownerrecordtext.go`, `heredoc_body_data_test.go`,
  `bash_governed_redirect.go`): restructured so HEAD's reading is the base and
  new readings only add refusals, with a HEAD-oracle test; one exemption (a
  bare `cat`/`tee` writing a heredoc to a file); zsh `>!` refused; governed
  write catches `>|`/`>&` via the tree. Package green before the last fix
  (B1: trust no tree `treeMisreadsLine` flags; B2: strip backslash-newline in
  `governedText`), which an agent is writing. Then: run
  `./le test unit pkg path ./internal/le/hookruntime/`, re-seal
  `hookSourcesDigest` (`internal/le/ai/hooks/fixtures.go`, value printed by
  `TestEveryStoredDigestMatchesTheTreeItRatchets`), `./le ai hooks unit`,
  commit all hook files and docs together. The zsh-versus-bash parse model is
  journal row 4e43d890a4 owned by `spec-hook-le-data-arguments.md`.
- MRAI: done on 2026-12-05. The red probes `TestRFC4271MRAIDefaultCandidate*`
  were replaced by the green `TestSendUpdateZeroIntervalDeliversEachUpdateExact`
  (two ze-test-judge runs, approvals in the commit), and their content is
  recorded in `plan/proposals/spec-bgp-mrai-pacing.md`.
- Not started this session: the ~25 judged drafts (run, stress, promote), the
  QEMU need-linux drafts and RFC1997 re-records, the earlier session-2 unit
  runs (hub, l2tp/cmd, config/cli timing), committing the remaining green
  session-2 work in coherent pieces.

## Session 4 state (2026-12-05/06, verify run 47505024609 and Dec 5 nightlies)

CI logs of this round: `tmp/ci-dec05/` (job-id named, ANSI stripped). Commit
namespace `a81aa2ee`; approval ledgers `tmp/commit-weakening-approved-a81aa2ee.md`
and `tmp/commit-rfc-approved-a81aa2ee.md`. Hand-written `Test-judge:` trailers
waiting for their commits are in `tmp/session/2026-12-05-232013/scratch/*-trailers.txt`.

Landed: 0ed63772a9 + srv6 lint (interoplab/bgp, half of HEAD's compile break),
a302c6a7bf (repo compiles generates YANG glue in the export), 1ba2fdaf8c (CI lint
-j, stage bound, cache 404), le launcher require_go, IPsec checkers (EAP peer
name, FWD default), 20d0b76785 policy-rename test/config conversions,
ed79f46aaa web graphical values, 54320bd2e4 registry/alias/launcher tests,
01709008ea retired-selector sweep, RFC ledger tests, inventory split.

HEAD STILL DOES NOT COMPILE `internal/component/bgp/reactor` tests: committed tests
call `*NLRIBatch` signatures whose production half is in the uncommitted
session-2 BGP lint set (reactor's dependency closure reaches ~44 modified
packages). Landing that set is the top remaining item; it needs the reactor
package to compile in the tree (another session's in-flight
`session_prefix_count_test.go` / `applyInstalledPrefixSection` edit blocked it).

Written and judged, uncommitted, tests green unless noted:
- policychain grouped decision lines (RunGrouped reports via shared `stmtTally`;
  refusal held until the deciding pass, `MatchRoute.CountRefusal`), filter_prefix
  and filter_path_asn tests, docs route-policy.md / bgp-policy.md /
  filter-path-asn.md: green. Plus the withdrawal rule (a statement judges only
  announced prefixes, RFC 4271 s9/s4.3; `statement_withdrawn_test.go`):
  unrun. Judge APPROVED `filter_prefix.TestBGPMatchPrefixListParity` (ledger
  row recorded) but the edits are NOT applied yet, in
  `internal/component/bgp/plugins/filter_prefix/bgp_condition_test.go`:
  "denied withdrawal beside accepted announce" (~143) → `accepted,
  sdk.FilterAccept, nil`; "denied withdrawal only" (~145) → `sdk.FilterAccept,
  nil`; "labeled denied withdrawal beside accepted announce" (~162-164) →
  `sdk.FilterAccept, nil`; replace ~165 with `{"labeled denied withdrawal
  only, zero Compatibility", nil, mpUnreach(1, 4, labeled([]byte{0, 0, 0},
  192, 0, 2)), nil, sdk.FilterAccept, nil}`; in
  `TestBGPMatchLabeledAllocatesNothing` assert after the warm run (outside
  AllocsPerRun) `NLRIDrops(NLRISectionMPReach)` == {7} and MPUnreach empty; in
  `TestBGPMatchAllocatesNothing` `NLRIDrops(NLRISectionAnnounce)` == {4} and
  Withdrawn empty; comments ~113-118, ~197-200, ~223-225 say a withdrawn
  prefix passes unjudged and is never dropped. filter-irr.md and the
  `keepWithdrawals` comment are corrected; `nlrisplit.LabeledPrefix`'s withdraw
  parameter is live (in-package caller), keep it.
- SSH login keeps the welcome (`cmd/ze/hub/session_factory.go` SetStartMode,
  `TestSessionFactoryOperationalLoginCarriesWelcome`) + fixtures
  monitor_remote_as_stream.go / plugin_fixture_10_process.go (trailers in
  `ssh-web-trailers.txt`): hub green apart from darwin-only reds; functional
  `monitor-remote-as-stream`, `pipe-review-remote-contracts` owed.
- `test/web/graphical-prefix-key-path.wb` on a statement rule key: judged, run owed.
- Prefix rule-order test: `test/draft/plugin/prefix-filter-rule-order.ci` +
  observer `p12PrefixRuleOrder` judged; promote and remove
  `test/plugin/prefix-filter-entry-order.ci`, `p12PrefixEntryOrder` and its
  Register line in one commit.
- Six policy drafts in `test/draft/plugin/` (one-instance, four RFC 8212
  final-accept configs, lg-auth-mode-unset) + `validate_corpus_lg_test.go`,
  `cmd_set_refusal_test.go`, `handler_bgp_test.go`, `same_members_test.go`
  (trailers in `policy-redesign-trailers.txt`): promote, then config/cli and web
  runs. Web goldens nav-show-policy, post-cli, post-cli-terminal owe
  `-update-golden` into scratch, a judge, then copy back.
- Lab fixtures answer the declaration query: ~65 sites through `answerQuery`,
  guard `TestEndpointFixturesAnswerDeclarationQuery` (947 run strings). Second
  revision unrun.
- BMP YANG tests + CLI screen width: `RFC8671-5.2-1` record re-taken; commit
  waits for a judge on another session's uint8 cast removals in the same file
  (whole file must be committed for the record to match).
- reactor `TestInitialSyncSuppressesAnotherProducersEORWhileItsOwnIsOwed`
  builds a pool-less reactor; l2tp/cmd `backend_linux_test.go` (Linux run owed).
- Commit compile gate (`internal/le/commit/compilegate.go`,
  `internal/le/repo/compiles/change.go`): written, unrun. It reverses the
  rejection recorded in tracked-build-gate.md; Thomas is having another session
  review it before he decides. Known defect: it compiles inside create without
  job admission.

Still red, classified: macOS-only (hub resolv/container/streaming, l2tp
TestConfig_*, config mirror, managed host samples, plugin/all positional order);
other sessions' (cli pending-change display, web terminal changes, plugin/all
YANGSchemaProviders, retired-selector hits in hookruntime/antigravity_test.go
tc-N ids, web port_check_test.go, fib mplsowner test, wiki.json Netlink line);
pre-existing timeouts config/cli (registry deep copy per validation) and le/rfc
(volume; inventory split landed, unmeasured).

Not reproduced yet (need runs): plugin 266 bus-plugin-own-section, 1209
rfc9774 replay, 1235 rib-withdrawal, reload 145 rfc7999. Nightly defects with no
journal row or spec yet: L2TP scale (16 sessions lost LCP), PPPoE PADR fd leak,
forked rib/static duplicate `show rib`, fib replay/IPv6 default tests, IPsec
out-of-sa notify, interop suite 9000s bound, QEMU guest lacks git, hosted-kernel
PPPoE integration tests. Owner: perf record on the Mac (`./le setup docker host
start`, then `./le perf record evidence`), push.

## Session 5 state (2026-12-06)

Landed 17 commits (each with scoped test evidence and judge approvals where
owed):
- CodeQL alerts #583 (`go/bad-redirect-check` at `return_to.go:48`) and #571
  (`go/unvalidated-url-redirection` at `lg/auth.go:359`): `705a14cb0c` restores
  explicit second-byte `/` and `\` checks in `IsSameOriginPath` alongside the
  full-string scan and adds `url.Parse` (`Scheme`/`Host`/`Hostname`/`Opaque`
  empty) returning `parsed.RequestURI()` in `SanitizeReturnTo` (also rejects
  malformed percent-escapes). Verified in `httpsession`, `lg`, and `web`.
- `ecd42cece8` (`lg` pageAssets + gosec annotations), `a21d8fe275`
  (`policychain` grouped reporting, withdrawal rule, `filter_prefix` parity
  edits applied & judged, `SameMembers`), `3182731f8f` (`ddos/flowspec`
  plugin-protocol event delivery), `1526108405` (`command` pipe column ordering
  and ambiguity fix text), `68470e89d4` (`le/repo/changed` reverse-walk stop at
  test-only importers), `35ce3a6a83` (`le/doc` unified consistency check +
  IS-IS emit-wiring allowlist), `ff16058291` (`cmd/ze/install` lazy root
  registration), `913191b197` (`engine.OnStarted`), `c7d87ce282` (`hub`
  operational SSH welcome + PTY fixtures), `5c46413ffc` (policy unit tests +
  5 verified policy `.ci` tests), `c4337c1844` (`bus-send-allow-list-namespaces`
  + exemption), `7044567e1d` (`ddos-flowspec-stopped-orphan-doctor.ci`, fresh
  judge), `4634c02717` (`bmp-receiver-bind-conflict-external.ci` + 3
  `bgp-best-route-start-*.ci`).
- `639ee524cb` (165 files): BGP `*NLRIBatch` pointer helpers, `rr` retired-
  target settlement, rewritten `rr/receive_owner_test.go` exercising the live
  `handleStateDown->sendDeparture->releaseEndedSource` path (honoring judge
  refusal of the earlier `stopDepartures()` rewrite), `doRemovePeer`,
  `gr`/`rs`/`cmd` lint + 3 `doctor-coverage` fixes, `.golangci.yml`, and 8
  re-recorded reactor RFC discrimination proofs. **HEAD now compiles
  `internal/component/bgp/reactor` tests cleanly again.**
- `2ba3fc843b` (75 files): ~65 lab fixtures through `answerQuery` +
  `TestEndpointFixturesAnswerDeclarationQuery`, `leArgv`, `register_stop_fence`,
  managed-fleet readiness poll `waitHubServesFleet`, and promoted
  `prefix-filter-rule-order.ci` (fixed `192.0.2.0/24` to `NEXT_HOP=1.1.1.2` so
  ingress coalescing in `session_read.go` keeps the two UPDATEs separate)
  removing `prefix-filter-entry-order.ci` and `p12PrefixEntryOrder`.
- `458976014d` (58 files): `plugin/server`, `l2tp`, `hub` readiness hold
  (`HoldPostStartup` / `announceReadyAfterSubsystems`), early plugin calls,
  command timeouts + Stage 1 check, per-plugin drain budgets, whole-daemon
  teardown (`TearingDown` / `SealOriginOwner`), `lookupCommandHelp` operator
  errors, and companion docs.

Still uncommitted in the working tree for next pass:
- `bgp/format` `*RawMessage` pointer set (`internal/component/bgp/format/*`,
  `bgp/event_attr_test.go`, `bgp/server/events*.go`, `exabgp/bridge/*`,
  `plugins/exabgp/wrapper_base64_test.go`, `plugin/process/recovery_sent_observer_test.go`,
  and the `format.AppendMessage` test callers in `reactor`/`rr`/`rs`/`adj_rib_in`/`rib` —
  wait for concurrent `rib` refactor to finish settling or commit cleanly once
  `forward_next_hop.go` compiles).
- `peer_static_wire.go` `unparam` (`prefixSIDAllowed`) + its 2 RFC test files
  (`draft_ietf_idr_linklocal_capability_announce_test.go`,
  `rfc2545_own_link_local_red_test.go`, already RFC-approved in `b40ddfa1`,
  owes 5 `./le rfc record` runs) + Linux-only `rfc4659_configured_ipv6_transport_integration_linux_test.go`.
- Config validation speed (`internal/component/config/*`, `bgp/config/*`,
  `pki/local_ca_validation.go`, `validate_registry_clone_test.go`) — run
  `TestRepositoryConfigsValidate` timed and land.
- Remaining judged working-tree test edits: `test/editor/*` (7), `test/install/*`
  (2), `test/ui/*` (5) + `ui_fixture_*`, `test/plugin/*` (7 edited in place),
  `test/web/graphical-prefix-key-path.wb`, plus `bgp_best_route_origin_distance.go`,
  `misc_fixture_observers.go`, `rfc8212_reload_fault.go`.
- Remaining drafts in `test/draft/plugin/` and `test/draft/web/`:
  `filter-wire-match-conditions-one-instance.ci` (needs-linux/QEMU),
  `export-chain-nexthop-precedence.ci` and `wellknown-no-advertise-egress.ci`
  (needs-linux/QEMU + 4 RFC1997 re-records), `enum-refusal-daemon-start*`,
  `bgp-bfd-profile-undefined-boot`, `bgp-listen-privileged-port-refused`,
  `llnh-refuses-without-link-local`, `kernel-capability-unused-starts`,
  `rpki-renamed-block-pki`, `session-editor-commit-{force,verify}`,
  `exabgp-script-exit`, `bus-route-ownership`, `drain-plugin-never-replies`,
  `diag-correlation-and-watchdog`, and the 5 `test/draft/web/*.wb` drafts.
- YANG `ze-raw-cmd` imports in `cmd/{announce,cache,update}/yang/` (`./le yang glue update`),
  lint outside bgp (~256 files), web goldens, doc-drift ledger deletion
  (`remove plan/doc-reviewed/5d346469.md`), and final `hookSourcesDigest`
  re-seal.
- Approval ledger cleanup owed once concurrent session's `forward_next_hop.go:1264`
  (`f.isIBGP undefined`) compiles: drop spent rows from
  `tmp/commit-rfc-approved-{a81aa2ee,b40ddfa1}.md` and
  `tmp/commit-weakening-approved-{a81aa2ee,b40ddfa1}.md` (commits `639ee524cb`,
  `2ba3fc843b`, `458976014d` landed cleanly).

## Session 6 state (2026-12-06)

Landed 18 commits (plus two sibling-session commits `0c97d3b675` and
`e9f9935452` that carried our freshly recorded RFC proofs and YANG imports):
- `0a6cdf937d` (`plan/doc-reviewed`: prune stale rows and remove rebased shard
  `5d346469.md`).
- `17c7c79558` (`adj_rib_in`, `rib`, `rs`, `bgp/server` lint & ASN-parse
  cleanups; `0c97d3b675` landed the 64-file `bgp/format` `*RawMessage` pointer
  set with our 7 fresh `RFC7313` / `RFC8277` discrimination proofs).
- `5ce0e3f767` (`bgp/reactor/peer_static_wire.go` `unparam` `prefixSIDAllowed`
  by hunk + 2 RFC tests + 5 fresh `DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY` /
  `RFC2545` discrimination proofs).
- `3377d3c3d6` (config validation speed: `LookupWithoutYANG` / `AllWithoutYANG`
  / `OwnedYANGModule` / `ReadDeclarations`, `TestValidationCopiesNoCompiledYANG`
  green, `TestRepositoryConfigsValidate` 977s -> 209.47s under `-race`, plus
  `cli` unknown-`show`-path refusal and `config`/`storage`/`pki`/`le/cli` lint).
- `23a520f0f8` (`config/artifact/http_policy_test.go` + 24 `config/yang` and
  compiler lint/test updates, judged).
- `eda1c12f5a` (11 live `test/plugin/*` + fixture updates, including
  `bgp_best_route_origin_distance.go`, `rpki-decorator-merge`, `plugin_fixture_14.go`
  `plugin14RIBWithdrawal`, `rfc8212_reload_fault.go`, `misc_fixture_observers.go`).
- `a58f9e12ed` (promoted 10 verified plugin drafts + `bgp-bfd-auth-ebgp-warn.ci`,
  including CI failures `1209` `rfc9774-as-set-receive-treat-as-withdraw.ci` and
  `1235` `rib-withdrawal.ci`, plus `diag-correlation-and-watchdog.ci`,
  `kernel-capability-unused-starts.ci`, `session-editor-commit-{force,verify}`,
  `rpki-renamed-block-pki`, `bgp-bfd-profile-undefined-boot`,
  `enum-refusal-daemon-start*`). Live `drain-plugin-never-replies.ci` passed
  unchanged (`2.6s`) after `458976014d`; obsolete "way A" draft removed.
- `8c98ec3532` (2 `test/install/*` dry-run `.ci` tests, 2/2 PASS).
- `44058e8d7c` + `5681fa7544` (all 9 UI `.ci` + fixtures, including fixed
  `ui_fixture_alias_peers.go` JSON array decode and `ui_fixture_web_commit_reject.go`
  boot-time EOR wait, 9/9 PASS).
- `94e49d14bf` (all 7 `test/editor/*` `.et` tests, 7/7 PASS).
- `217b6e19b6` (`bgp/rs,rr`: product fix for CI failure `266`
  `bus-plugin-own-section` + sibling `bgp-rr` path so unannounced optional
  `receiveGate` never wedges `FencesLiveForwards`, with `waitColdRouteSource`
  and new unit tests in `rs` and `rr`; `bus-plugin-own-section` PASS 7.1s).
- `0cab0989ec` (35 files: Batch 1 non-BGP, BMP, and RPKI lint across 16
  packages, 16/17 green; only darwin-only host samples test in `managed`).
- `f269133754` (28 files: Batch 2 non-BGP lint across 17 packages, 17/17 green).
- `90434955ee` (promoted all 5 verified `test/draft/web/*.wb` drafts +
  `test/web/graphical-prefix-key-path.wb`, 6/6 PASS).
- `63ce518d31` (`docs/architecture/command-ownership.md` + `cmd/show/goroutines.go`;
  the 3 `ze-raw-cmd` YANG files landed in `e9f9935452`).
- `3dcab67c2a` (`rpki/rtr_session_test.go` + 2 fresh `RFC8210` proofs).
- `d2ff3926b4` (9 doc anchor and guide sync edits).

Remaining after Session 6 (blocked on concurrent `spec-ze-loads-kernel-modules-on-vendor-kernels`
edits in `internal/component/kernelcap/loader/register_cmd.go` and
`duplicate doctor check kernel-modules` init panic):
- Batch 3 non-BGP lint + hookruntime (re-run once `kernelcap`/`doctor` settles):
  `chaos/orchestrator`, `doctor`, `le/doc/yangcontract` (+ 13 `ui_fixture_le_*`
  files), `le/site`, `le/hookruntime` (+ `.claude/hooks/README.md`,
  `spec-workflow.md`, `HOOK-FRICTION.md`, then re-seal `hookSourcesDigest`),
  `plugin/all`, `cmd/ze/hub` (+ `docs/architecture/pki/tls-listeners.md`), `web`
  (+ check the 3 web goldens).
- Two RFC-tagged non-BGP lint files already RFC-approved in `tmp/commit-rfc-approved-da28bea1.md`
  awaiting `./le rfc record`: `internal/component/lg/rfc8522_handler_test.go`
  (36 revert records) and `internal/component/config/{archive_secret_test.go,rfc7617_archive_credentials_test.go}`
  (6 mutant records).
- Linux/QEMU items (run in QEMU or on `claude` once `kernelcap` settles):
  - 4 `needs-linux` plugin drafts: `filter-wire-match-conditions-one-instance.ci`,
    `bgp-listen-privileged-port-refused.ci`, `export-chain-nexthop-precedence.ci`,
    `wellknown-no-advertise-egress.ci` (+ 4 `RFC1997-Well-2/3` records).
  - Linux-only files: `rfc4659_configured_ipv6_transport_integration_linux_test.go`,
    `internal/plugins/firewall/nft/{restore_linux.go,restore_batch_linux_test.go}`,
    `internal/plugins/iface/netlink/native_access_linux_test.go`,
    `test/plugin/{init-from-refused.ci,start-refuses-loose-mode.ci}` (hit macOS
    `/var -> /private/var` symlink guard only).
  - Doctor `150`/`174` JSON confirmation on `claude`.
- Remaining 4 small test items to diagnose/verify:
  - `test/draft/plugin/{bus-route-ownership.ci,exabgp-script-exit.ci}` (timed
    out after `6ce857621d` ExaBGP RIB opt-out; re-check against new RIB opt-out
    contract), `test/draft/plugin/llnh-refuses-without-link-local.ci` (failed 15s),
  - `test/reload/rfc7999-blackhole-agreement-removed-by-reload.ci` (teardown
    withdrawal cured by `458976014d`; stage 1 `b-holds` did not appear on Mac run),
  - `internal/component/config/artifact/raw_session_rpc_test.go`
    (`TestArtifactSessionNativeEditingForms`: `~ activate bgp` did not cancel
    `~ deactivate bgp`),
  - `test/ui/show-column-order-absent-unchanged.ci` (recorded-red subject).
- Ledger cleanup once `kernel-modules` init panic clears: run the printed
  `./le --name commit-approval-da28bea1 commit approval clean ...` for
  `3dcab67c2a` and prune spent rows from `b40ddfa1`/`a81aa2ee`.
- Owner-only items unchanged: push `main`, Mac `./le perf record evidence`,
  `../gh-pages` site publish, ExaBGP `C-3..C-8` decisions, and `compilegate`
  review decision.

## Session 7 state (2026-12-06)

Landed 14 commits (all scoped tests, independent reviews, and test-judge approvals recorded):
- `60e33c5364` (18 files: Batch 3 non-BGP, BGP plugin, and tooling lint cleanups across 12 packages + `internal/test/cli/cmd_lg.go` `LGAuthModeOpen`).
- `d8a057ece8` (`internal/component/web` CLI notice separation, `NewRequestWithContext`, `port_check_test.go`, and judged `nav-show-health.txt`).
- `c6213470b6` (21 files: `cmd/ze/hub` lint cleanups, `ze_web`/`ze_bgp` tagged test splits, and `docs/architecture/pki/tls-listeners.md`).
- `688dd0dd55` (all 13 `ui_fixture_le_*` files for `leArgv` and current `docvalid`/`evidence-vpp`/`ste` producers).
- `7c63392106` (promoted `bus-route-ownership.ci` and `exabgp-script-exit.ci` switched to ExaBGP API 6 `peer * announce route` so default `on-exit withdraw` and `external { on-exit keep; }` override are genuinely tested after `6ce857621d`; marked `rfc7999-blackhole-agreement-removed-by-reload.ci` `option=needs-linux`; synced `docs/architecture/api/process-protocol.md`).
- `ab986a9798` (`plugin/server/startup.go` product fix: `signalStartupComplete` returns early via `startupFailed()` when `startupErr != nil`, skipping `SignalPluginStartupComplete`/`StartPeers` and post-startup hooks while still settling `LastStopBootRefused`; promoted `llnh-refuses-without-link-local.ci`, PASS 15.0s).
- `87e7559058` (`cli/editor_pending_diff.go` product fix: elide reversed no-op activation toggles in `PendingReview` across containers, all `NodeLeaf` types, leaf-list members, pre-rename toggles, and post-toggle copies without altering change-file ops; aligned judged `TestArtifactSessionNativeEditingForms` with `PendingReview` output; updated `docs/architecture/config/change-file-structural-ops.md`).
- `b53b9e4a15` (21 files: `internal/le/hookruntime` security hardening closing all 5 findings from the 4th review — zsh/bash `awkNameBinders`, GNU awk `@/.../` + `system`/`getline`, `\r`/`\x00` AST guards, `substitutionMark` preservation on comma-less brace groups, `braceMayCloseUnquoted` closing prefix/ANSI-C/subshell/escape desyncs — plus all 22 lint fixes and 5 companion docs; 5th independent security review PASS, 0 lint issues, package tests ok).
- `569c9d0eb3` (refreshed and independently judged `post-cli.txt`, `post-cli-terminal.txt`, `nav-show-policy.txt`; `TestWebHandlerGoldenOutput` ok).
- `3af9514a62` (`internal/component/config` archive credential tests + 6 re-recorded `RFC7617` mutant proofs).
- `4b1bd9d069` (`internal/le/ai/hooks/fixtures.go` `hookSourcesDigest` re-sealed after `TestEveryWatchedHookSourceDiscriminates` PASS; `./le ai hooks unit` 33/33 passed).
- `8951ded4f9` (`internal/component/lg/rfc8522_handler_test.go` + 36 re-recorded `RFC8522` revert proofs).
- `0fcb5e7439` (`nft` Linux lint cleanups and `netlink` `synctest.Wait` race ordering fix) and `9cc0becfa0` (`init-from-refused.ci` and `start-refuses-loose-mode.ci` `option=storage:value=disk`). Verified in a detached worktree on `claude` (Linux): `nft` + `netlink` `-race` unit tests 2/2 ok, `init-from-refused` + `start-refuses-loose-mode` 2/2 PASS, `rfc7999-blackhole-agreement-removed-by-reload` PASS (1.8s).

Remaining items (small Linux/QEMU tail + owner decisions):
- Linux-only RFC test file (already RFC-approved in `tmp/commit-rfc-approved-b40ddfa1.md`, needs Linux `./le rfc record`): `internal/component/bgp/reactor/rfc4659_configured_ipv6_transport_integration_linux_test.go`.
- 4 `needs-linux` plugin drafts in `test/draft/plugin/` (run on Linux/QEMU, promote, and for `wellknown-no-advertise-egress` re-record 4 `RFC1997-Well-2/3` proofs on Linux; approvals held in `b40ddfa1`): `bgp-listen-privileged-port-refused.ci`, `export-chain-nexthop-precedence.ci`, `filter-wire-match-conditions-one-instance.ci`, `wellknown-no-advertise-egress.ci`.
- Doctor `150`/`174` JSON confirmation on `claude` (Linux), and `test/ui/show-column-order-absent-unchanged.ci` (recorded-red subject).
- Owner-only items: push `main` (`./le commit push "<owner authorisation>"`), Mac `./le perf record evidence`, `../gh-pages` site publish, ExaBGP `C-3..C-8` decisions in `plan/release/fixes/spec-exabgp-origin-intake-compatibility.md`, and `compilegate` review decision.

## Session 8 state (2026-12-06)

Landed 4 commits (all verified in detached worktrees on `claude`, Linux x86_64, with independent `ze-test-judge` approvals and fresh RFC proof):
- `cd39d131ae` (`internal/component/bgp/reactor/rfc4659_configured_ipv6_transport_integration_linux_test.go` + fresh Linux `RFC4659-3.2.1.1-1` positive discrimination record, PASS 0.38s intact / FAIL under `buildMPReachVPN` revert).
- `afa4c616f9` (promoted 3 verified `needs-linux` drafts from `test/draft/plugin/`: `bgp-listen-privileged-port-refused.ci` PASS 15.0s, `export-chain-nexthop-precedence.ci` PASS 2.6s with fresh judge approval, `filter-wire-match-conditions-one-instance.ci` PASS 960ms judged APPROVE (a)).
- `d2dfc1c4aa` (`test/ui/doctor-aaa-unreachable.ci` and `test/ui/doctor-kernelcap-denied.ci`: captured untruncated Linux `ze doctor --json` output on `claude` proving the sole `severity: "error"` diagnostic in both was `doctor-ppp-original-unit-attachment` from `l2tp { enabled true }`; disabled `l2tp` in `doctor-aaa-unreachable` while keeping `l2tp.auth.radius` probed, and switched `doctor-kernelcap-denied` to `flowexport-conntrack=denied`; both judged APPROVE (a) and verified PASS 2/2 on `claude`, 1.2s / 299ms).
- `aacffc44bb` (`test/ui/show-column-order-absent-unchanged.ci` and `internal/test/fixture/ui_fixture_show_column_order_absent_unchanged.go`: switched from `show bgp peer 192.0.2.1 detail` to undeclared 10-field `show bgp healthcheck p1`; verified on `claude` PASS 1.2s intact -> FAIL 972ms with `RegisterChildBoundary(cmdBgp, isFamilyArg)` removed -> PASS 1.2s restored; judged APPROVE (a)+(b)).

Remaining items (all require owner action):
- `test/draft/plugin/wellknown-no-advertise-egress.ci`: already verified PASS (3.1s) on `claude` and RFC-approved in `tmp/commit-rfc-approved-b40ddfa1.md`, but re-taking its 4 `RFC1997-Well-2/3` `.ci` discrimination proofs on `claude` is blocked by missing IPv6 loopback addresses (`fd00::2`, `fd00::3`, `fe80::1`) on `claude`'s `lo` (`./le setup install` requires `sudo`). Once added on `claude`, promote the draft, refresh the judge approval hash on the promoted live file, run the 4 `./le rfc record` commands on `claude`, and commit.
- Owner-only items: push `main` (`./le commit push "<owner authorisation>"`), Mac `./le perf record evidence`, `../gh-pages` site publish, ExaBGP `C-3..C-8` decisions in `plan/release/fixes/spec-exabgp-origin-intake-compatibility.md`, and `compilegate` review decision.
