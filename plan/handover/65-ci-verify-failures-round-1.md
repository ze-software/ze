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

## Next steps

1. Wait for (or re-run) the open agents' work: bgp lint hugeParam, lint outside bgp, selected-output diagnosis, remaining functional tests, ddos-flowspec + judged edits.
2. Once the tree compiles, run each owed scoped test (package by package, `./le job run ... quiet`), fix reds.
3. Independent review of the protocol changes (BFD early calls, command timeout, delivery graph) before commit.
4. Commit in coherent pieces through `./le commit create`; acknowledge other sessions' concurrent edits (policy work in `bgp/reactor`, `policychain`, `filterapi`, `filter_*`, `pkg/plugin/sdk`, `config/yang/compiler`).
5. Re-seal the hook digest last; promote the draft `.ci`.
6. Put the ExaBGP origin-intake design choices to Thomas.
7. Ask Thomas to push; read the next CI run; repeat.

Known false hook refusal: a Bash line running `python3` or `mkdir` with a
heredoc in `tmp/ci-logs` is refused as "names tmp/spec-design/" though it
does not. Not worked around.
