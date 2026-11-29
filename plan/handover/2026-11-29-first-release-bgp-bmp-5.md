# Handover: first-release BGP and BMP, session 5 (2026-11-29, Linux server)

Continues plan/handover/2026-11-29-first-release-bgp-bmp-4.md; items keep its numbers. Ended at the context threshold.

## Decisions waiting on Thomas

| # | Decision | Recommendation |
|---|----------|----------------|
| S | Settled 2026-11-29 (435dec1a03, plan/records/ruling-essential-services-hold-boot.md): interfaces, firewall, FIB, RIB, IGPs and BGP hold the boot; every other service is additional and is left out and reported. Still open with him: whether static routes and the BGP policy plugins (RPKI, prefix and AS-path filters) are essential | Ask him |
| W3 | Relocation exception after "no section is exempt" in ai/META-DECISIONS.md (text in session 4 handover) | Accept as written |
| 5a, R, Q, D | Unchanged from session 4 | As in session 4 |
| 6b design | Approve the departure of plan/release/fixes/spec-bmp-locrib-dump-end-of-rib-before-routes.md from docs/architecture/core-design.md "Redistribute Late-Join Replay" (per-collector dump token, End-of-RIB only after replay-complete, idle reset). Needs a clean design judge first, then presentation by the main session | Approve after judge |
| 5c choice | spec-snapshot-builds-and-built-commits C-1: compile check in commit create report-only (b) or left to CI (c); refusing (a) would reverse his "no gate refuses a commit for a red" rule | (b) |

## Landed this session

| Commit | What |
|--------|------|
| 6f6437bb09 | Item 5b: stale spec and producer citations repointed |
| 352be2b0f8 | Item 5 (old #13): RFC 2918 peer-not-up test proves no re-advertise; RFC2918-4-3 record (hand-written paired mutant), judged |
| 73620e2fbf | Item 14: reactor fixture dispatches operator commands through Dispatcher.Dispatch (AAA); LLGR caller uses the keyword grammar |
| 0359f97915 | 6e: statistics-timeout description; AC-69 test; journal row fixed |
| (BMP sender commit, after 0359f97915) | 6g errNotConnected silent counted drop (mirroring loss documented), AC-5 per-stream previous-body dedup, 6f transmit-queue knob and double-report fix; two tests judged |
| 99516e0474 | show static omits the address of an interface-only next hop |
| (bgp-rib commit) | bgp-rib received-UPDATE drops logged and reported (doctor-bgp-received-update-dropped) |
| (fixture commit) | 6h bmp-locrib proves the route (static cover, lingering peer); new test/plugin/bmp-slow-collector-reset.ci; 80/80 stress each, red under break |
| 0edf04efcb | ze.plugin.connect-back.timeout and a plain connect-back error |
| fca85a8e99, 837c7bc252, f087675a94 | 6b spec reconciled with landed code and first judge's fixes; plugin-relationships.md best-change subscribers corrected |
| 058ae39ebb, 773c361f6d | 5c design pass; space.go Design header |

Item 3 follow-up: logged docker create peaked at 49.8 s and start at 6.8 s, then in the last feature run gobgp took create 69.2 s and start 49.3 s; the 2-minute bounds still hold but the margin under load is small.

## In flight when this session ended (check their state first)

1. bgp-protocol feature run (./le feature run feature bgp-protocol). Attempt 5 (log tmp/session/2026-11-29-141937/scratch/feature-run5.log) passed 7 scenarios, then bgp-ebgp-gobgp failed because gobgpd only started about 2 minutes in (docker create 69 s, start 49 s under other sessions' load) and the checker's wait ran out; nothing recorded. Rerun on a quiet host. Earlier attempts: one passed 19 interop scenarios then lost bgp-med-ibgp-ordinary-post-selection-removal-gobgp to host load (passes alone on a quiet host, 3m41s); two never set up because docker info exceeded the harness's 15 s probe under other sessions' load. If the probe fails again, record a journal row: a single 15 s docker info probe fails a one-hour run. Then remove .claude/worktrees/bgp-bmp-evidence and .claude/worktrees/item1 (item 4).
2. 6b spec: an agent is applying the second judge's remaining fixes (census row for internal/test/fixture/rfc4271_prospective_capture.go, presentation sixth before/after, deliverables) and committing; then re-run ze-design-judge, then present to Thomas.
3. 5c spec: an agent is shortening a journal row (gate-fires-outside-its-population, owned by spec-gates-share-one-semantic-population) and fixing three stale sentences, then committing; then re-run ze-design-judge. The judge tool refused to record a verdict claiming docs/contributing/ze-go-style.md "Ze Go cheat sheet" unread although it was read: that row is the defect.

## Open

1. Implement ruling S: each plugin declares essential-at-boot in its registration (extend the FatalOnConfigError/failure-policy mechanism, no central list); runPluginStartup stops ze only for an essential plugin's failure and drops and reports an additional one; update the process-protocol and route-selection Design decisions rows, DESIGN-HISTORY row 996, the plugin-infra door, docs/guide/plugins.md "When a Plugin Fails", and both earlier ruling records; add a unit test at runPluginStartup level per class. bmp-locrib-external-refuses then passes as written (BMP is additional).
2. 6a (bmp-late-attach-and-forked, depends on 6b), 6c (bmp-sflow-export-rfc-defects, needs design approval), 6d remaining ACs (AC-5 done in the BMP sender commit; mark it in the spec).
3. TestIncomingPrivateOpenKeepsSelectedGeneration: owed -count=20 run, then a judged fix.
4. spec-doctor-coverage-7-bgp-plugins owned-rows line for help-text-describes-superseded-behaviour 2026-11-10 is now fixed and can be removed (needs that spec's doors).
5. spec-config-yang-compiled-at-build-time lacks nine design pages in its required reading (pre-existing).
6. docs/architecture/api/process-protocol.md has three stale source anchors (candidateDisseminationGraphs, AddStartupSubscriptionsIn, SubscribeEvents).

## Reds seen that are other sessions' work

bgp/reactor four TestRFC2545* re-advertise tests; bgp/plugins/rib TestRFC8212SourcePolicyRIBWriteRefusedFailsPhase; internal/test/fixture TestPluginObserversWaitForTheScriptedPeer (bus-send-allow-list-namespaces), TestToolFixturesReachTheirProducer, TestRulesFixtureRootAliasesReachOnlyOwnedTree; ./le doc yang-contract help-shape (a BGP next-hop summary); le build briefly broken by internal/le/hookruntime/specdoors.go and the le cross-compile by internal/component/l2tp/pppoe/subsystem.go.
