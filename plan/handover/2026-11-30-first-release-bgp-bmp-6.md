# Handover: first-release BGP and BMP, session 6 (2026-11-30, Linux server)

Continues plan/handover/2026-11-29-first-release-bgp-bmp-5.md; items keep its numbers. Ended at the 400k context threshold.

## Decisions waiting on Thomas (asked, unanswered)

| # | Decision | Recommendation |
|---|----------|----------------|
| C-11 (was asked as "question 1") | When a mandatory plugin fails at boot: (a) ze start exits 1, (b) ze runs management-only (CLI/SSH up, no routing). Written into child 1 of the plugin-mandatory set as C-11 (renumbered from C-9) | (a): (b) opens SSH while the firewall is down |
| 6b | Approve plan/release/fixes/spec-bmp-locrib-dump-end-of-rib-before-routes.md (judge approved, digest 5f9ab602512f; presented in session 6) | Approve |
| cache | Did Thomas run go clean -cache at about 04:45Z 2026-11-30? The shared Go cache was emptied whole mid-build; no session transcript holds the command | Ask |
| Q | Build the amd64 docker-host image (disk now fine: 17G /, 48G cache) | At a quiet moment |
| feature run | bgp-protocol feature run cannot pass while other sessions break the live tree (L2TP subscriber work broke it twice). Wait for a quiet hour, or move spec-snapshot-builds AC-1 (labs build a snapshot) into the first release | Wait for a quiet hour |

Still to ask after the set is judged (one at a time): plugin-mandatory C-3 (fatal plugin set no crashes while running), C-5 (2026-11-26 cases), C-6 (borderline essential plugins incl. irr, kernel, routing-table, policy-routes; firewall-irr left out holds back its whole table), C-7 (plugin declaring nothing counts yes, or every registration writes yes), C-8/C-9 of child 2 (plain-display notice counts entries; web workbench rows), C-10 of child 1 (failed recovery of a yes plugin on a running daemon); and the departs rows of child 1.

## Settled and recorded this session

| Commit | What |
|--------|------|
| 930faf7ff6, 76e8159a71, 7d89bbc6f7, aeef8eae33, 5c30285efe | Ruling record plan/records/ruling-essential-services-hold-boot.md: static routes and every BGP filter (filter_modify, filter_irr included) essential, RPKI not; then replaced by plugin { mandatory { } }: every plugin registers yes (a plugin may declare no), implied, operator writes no; operator may write no for anything, doctor warns for essential services |
| fb64135ae9 | META-DECISIONS boot bullet rewritten to the mandatory rule |
| f6e99a3adb | META: plain spec relocation owes no door read (W3) |
| c50928719c | META: history records keep their paths (5a; already the tooling's behaviour) |
| b9b72a4d8b | META: no non-Linux system is a release target |
| 54b2113d2b | Release check vets and lints Linux only (vet-platforms stage and five non-Linux lint flavours removed; lint coverage owes only Linux-selectable files; judged test change) |
| a27a76b716 | le: a Read of a gated page records its sections for the design judge (false "section unread" refusals) |
| 65f377317e | le: store trim names the shared cache it trimmed via the checkout |
| 70a20939a6 | interoplab: a slow docker info is retried up to 2 min, a dead daemon fails at once |
| 35be7d8059, edf9d5bd5d, 8dc1973686 | core-design.md Facts: git index-lock behaviour measured on git 2.43.0 (autoRefreshIndex, --numstat compares content, GIT_INDEX_FILE, git status honours GIT_OPTIONAL_LOCKS, commit-to-commit and --cached diffs never lock) |
| 4f3315cb76 | 6b spec plans the bgp-bmp replay-complete row (then judge APPROVED) |

R and D (session 4) are answered by the mandatory design: a mandatory plugin that fails on reload refuses the reload; a no plugin is dropped and reported; the process-protocol choice-A row is rewritten by child 1.

## In flight at hand-off (check each first)

1. Plugin-mandatory set, plan/release/fixes/spec-doctor-reports-failed-plugin-startup.md (umbrella) and children -1-mandatory-value-holds-boot, -2-mandatory-implied-display (APPROVED f54b5e51e39f), -3-essential-service-warning, -4-mandatory-declaration, -5-fatal-on-config-error-removed (APPROVED 22b1ab53c1da).
   - Child 1: agent fixing judge refusal 2f17119ad6f5 (two process-protocol sentences, reload-context and compensation for no plugins, C-11 option (b) management-plane set, renumber C-8/C-9 to C-10/C-11, seven/six settings, graceful-restart.md and capabilities.md 9c into AC-14). Then re-judge.
   - Child 3: agent fixing refusal 0b995a271a5b (firewall-irr consequence, doctor message names the measuring process, extend PublishDeclaredSchemasForInspection, isis-4 row). Then re-judge.
   - Child 4: agent writing the last 39 page rows and adding route-filter to AC-22's word list. Then judge.
   - Umbrella: once children pass, one cleanup pass: children table (AC ids incl. AC-31, AC-32; choices C-3..C-11), remove the copies of children's ACs and tests from 7114ff7df0, AC-10 fix wording, then judge. Then present the set to Thomas whole.
   - Per-spec state and handoffs: tmp/session/2026-11-29-195012/state/session-state-doctor-reports-failed-plugin-startup-fe083c19-344a-4a60-bfe3-a660fb8bacc3.md.
2. Snapshot-builds spec (5c, plan/post-release/engineering/spec-snapshot-builds-and-built-commits.md): C-1 answered (c). Eight judge refusals, last cd7409ac3205, all on AC-11 (git reads that lock the index). A strongest-tier agent is redesigning AC-11 as one rule in gitenv chosen from argv, applied to every git process le starts, with a boundary check instead of a per-reader table. Then re-judge, then present to Thomas.
3. Feature run (item 4 / F1): four attempts this session; best passed 9 scenarios. Causes: cache emptied (who ran it unknown), another session's L2TP build break (twice), docker info flake (fixed in 70a20939a6). Rerun only on a quiet tree. Then remove .claude/worktrees/bgp-bmp-evidence and .claude/worktrees/item1.

## Open (unchanged from session 5 unless noted)

- 6a (bmp-late-attach-and-forked, depends on 6b), 6c (bmp-sflow-export-rfc-defects, needs design approval), 6d remaining ACs (AC-5 done; mark it in the spec).
- TestIncomingPrivateOpenKeepsSelectedGeneration: owed -count=20 run, then a judged fix.
- spec-doctor-coverage-7-bgp-plugins owned-rows line for help-text-describes-superseded-behaviour 2026-11-10 can be removed.
- spec-config-yang-compiled-at-build-time lacks nine design pages in its required reading.
- process-protocol.md: three stale source anchors (candidateDisseminationGraphs, AddStartupSubscriptionsIn, SubscribeEvents).
- Item 3 follow-up: docker create took up to 1m47s under load (bgp-best-route-transit-bird); the 2 min bound holds with little margin.
- Cost note for Thomas: the per-page Design documents derivation owes hundreds of rows for specs touching plugin/server or config; agents ran out of context and twice generated "silent" verdicts unread (caught and redone).

## Reds seen that are other sessions' work

internal/le/hookruntime/ownerrecord.go exhaustive lint on the redirect-operator switch (uncommitted edit of another session); ./le doc check all red on published references and wiki catalog; L2TP subscriber refactor in progress (pppoe/subsystem.go, authradius/coa.go) broke the cross-compile at 07:3xZ.


## Addendum at 08:29Z (after the hand-off was written)

- Child 2 APPROVED (f54b5e51e39f) and child 5 APPROVED (22b1ab53c1da); keep their choice ids (child 2: C-8 plain-display notice, C-9 web workbench).
- Child 1: refused again (34e807cde3ab); an agent is fixing AC-8 against yang-config-design.md and doctor-and-health-checks.md (a no endpoint's refused schema join or missing binary: the value wins, its section is not applied and is reported), ospf/bfd-client.md departs row, ci-format.md agrees, and registry.SetupFailedHard decided by the value. Its choices are now C-3, C-5, C-10 (failed recovery of a yes plugin), C-11 (exit vs management-only; (b) starts interface, sysctl, iface-dhcp when used, firewall). Then re-judge.
- Child 3: an agent is writing the last five page rows (web-interface, storage-backends, config-editor, authentication, zefs-format) and finishing crash-capture.md and config-archive.md. Then re-judge. A door/comment contradiction on whether the doctor query starts programs (runChecks comment vs ai/doors/plugin-infra.md) joins child 3's AC-19 correction.
- Child 4: refused (358e445457f6); an agent is bounding the quoted bad word with clampDeclared/validateDeclaredText and fixing stale Phase/R-6 and the AC-33 id. Then re-judge.
- Snapshot-builds AC-11 redesign agent still running (one gitenv rule from argv, boundary check).
- Umbrella cleanup still owed after the children pass: Children table ids (child 1 AC-31, AC-33; child 4 AC-32), choices C-3..C-11, removal of the children's ACs and tests copied from 7114ff7df0, AC-10 fix wording.
- This session stopped dispatching new work at the context threshold; the next session continues from here and the per-spec state file.

- 08:35Z: child 3 has every page row (bf3dc92aa6); owes a judge. Snapshot-builds AC-11 redesigned in 31896d42aa (every git diff built by gitenv over a private index copy, a git-diff-route gate in ./le arch tier check; git status gets GIT_OPTIONAL_LOCKS=0 from le's environment by a before-dispatch hook); owes a judge, and new owner choice C-2 (accept the two rules, or one starter for every process le starts).
- 08:45Z, all agents finished. Child 4 fixed (22c142f7cf: clampDeclared and validateDeclaredText move to pkg/plugin/rpc, quoted words bounded, internal/component/command joins); owes a judge. Child 1 fixed (867e61d166: AC-8 survivor for a no endpoint whose schema join is refused, AC-34 removes the hub setup gate and lets the value judge hard setup failures, bfd-client and ci-format rows) but NOT finished: cmd/ze/hub and internal/component/config must join its Subsystems changed (bullet text in the per-spec state file), then read doors hub-engine, config-yang, appliance and the Design decisions sections the hook names, write the rows those directories derive (re-judge child 3's 33 config rows against child 1's change, do not copy), then a judge. Next session order: child 1 subsystems and rows; judges on children 1, 3, 4 and snapshot-builds; umbrella cleanup; present the set and snapshot-builds to Thomas.
