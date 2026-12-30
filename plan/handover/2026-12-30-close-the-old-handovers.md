# Close the old handovers

On 2026-12-30 Thomas was shown the 14 handover pages nobody worked on, and
ordered: "can you work on these we need to close them". Two are closed. The work
for most of the others is written in the working tree and waits for tests, a
judge and a commit. No spec owns this. He has not ordered a push.

## RESUME HERE

Two commit namespaces hold judge approvals. Give `./le commit create` the right
one: `session 3e4c0971` for packages 5 and 6, `session b74c870c` for 3, 7 and 8.
Board name: `hand14-claude` (`./le coord report`). `win10-agy` still holds an old
claim on the handover folder; ours was recorded beside it with `force`.

S is `tmp/session/2026-12-30-140846/scratch`. `S/reports/<agent id>-<n>.md` holds
each agent's full report: its exact files, its owed commands and what a judge
must decide. A report is a claim, so read the producing code before acting on it.
T is `tmp/session/2026-12-30-182806/scratch`, of the second session.

Take "Packages" in this order: 5 with 6, 3, 8, 7, 9. Each is a commit of its own:
run its tests, get its judge, commit, remove the handover page it frees. Then do
"Pages" and remove this page.

- A judge wants staged disclosure: the units and their sources first, the diff
  second, the code and the reasons last (`ai/skills/ze-test-judge.md`).
- An agent brief that names a file is refused until this session has read that
  file's README and design pages with the Read tool.
- The Mac is loaded: a test build of the hub takes from four to ten minutes. Run
  it in the background, one CPU-heavy job at a time.
- The server is for committed code. `~/tmp/hand14-fn.sh` is a working script for
  it: it sends a bundle of `main~400..main` and never fetches from GitHub. A fresh
  checkout has no generated YANG, so run `./le yang glue update` in it before a
  functional test.

## Committed

| Commit | What |
|---|---|
| a0776cc0e4 | A `::` listener serves IPv4 again. Both SSH tests passed by name on Linux. Owed there: `./le test bgp plugin --pattern source-access-dual-stack` |
| c3732116ca | The rules `documentation` and `writing`, and the pages on design approval |
| fdcdd8d222 | The agent rules handover removed |
| fa97611580 | Package 4: no unsigned write to the disk of an appliance. Owed there: `TestPreparedGokrazyRuntimeBuildsOffline`, which met a file another session was still writing |

## Packages, uncommitted

1. **Planning edits** (a76ad14af9d85c591, a4f9a59a473b1a990). Committed as
   6c7be39f3f, but for what the tool refuses:
   spec-rfcgate-2-deferred-unrun-interop-trees (no "Existing Mechanisms" section)
   and the journal page `unwired-feature`, whose new row it owns. Also left: the
   interop page (shared with another session), the GoBGP lab image (now Go 1.27,
   build owed), and the one-owner-per-domain-fact umbrella, which is ready to
   remove once it has an independent review record.
2. **RFC summary review gets an owner** (a36d5b72575d8560c). Committed as
   580e42e7fd, and its handover page is removed. Left:
   spec-bgp-deferred-confederation-otc, which the tool refuses for a missing
   "Existing Mechanisms" section. Until it lands, spec-rfc-summary-review holds the
   journal row for the AIGP default in a confederation.
3. **The `~/tmp` hook refusal** (a803f3d0bb4f90a6f, judge ac15e67a1673bb9d1).
   Committed as 9024acae58, with both breaks watched red and the hook fixtures
   green. Nothing is owed on the code. The page `2026-12-05-hook-false-refusals.md` can go when
   the three items of its last section are in the specs it names. The hint item is
   there; the other two were not checked.
4. **Security: unsigned appliance update addresses.** Committed as fa97611580. One
   gap needs an owner: after a switch and before the reboot, a holder of a second
   signed statement can overwrite the chosen root slot with unsigned bytes,
   because `/update/root` writes before it checks. Two reds of its packages are not
   its own: govpp differs from upstream with no patch since da9f32740c, and the
   module download cache of gokrazy is not populated on this Mac.
5. **Security: hub listeners and certificates** (ad5977a3de42ab866). A looking
   glass started by environment variable with no `auth-mode` was served without
   login on `0.0.0.0:8443`, against the ruling of 2026-11-24. Fixed in the tree and
   reviewed. The reload path compares the same settings and has no such hole. The
   judge approved all eight units, edits A to E are applied, and every one of its
   tests is green on the Mac (`T/job-unit-pkg-72f321e7.log`). Owed: the bare
   `ze_core` build, lint, and commands 6 to 9 of the report, then the commit.

   That run of the hub ended early: `TestStartOmissionKeepsRowsWhenTheTextCannotBeRead`,
   an uncommitted test of another session, panics on purpose-written code
   (`start_omission.go`), so no test of a later file ran. To see the rest, name the
   tests with `run`. Reds of that run that no package here explains, causes not
   looked for: `TestManagedServerStopJoinsStoredRead` and
   `TestOwnerStopEndsLiveConnection` (no listener in the list),
   `TestSessionEditorRefusesUndeclaredClient` (a permission refusal comes first),
   and four `TestCheckKeyFilePath...` (the Mac's `/private` prefix in the path).

   The hub's main file
   holds lines of another session that call its untracked files
   (`start_omission.go`, `earlier_config_health.go`, the `runningconfig` package):
   commit by hunk, or with them.
6. **Hub reload and startup** (a759b88272cf5dd15). Moving an MCP listener or
   editing its access list no longer needs a restart. An instance drain waits for
   a late plugin; that cause is an inference, and its command 4 (50 runs under
   load on Linux) decides.

   A failed start gave an operator's bad setting `doctor-internal-defect`, which
   says "Nothing in the configuration causes it". It now gives
   `doctor-start-refused`, and two builtins with one wire method raise the event of
   a defect, in the daemon and in `ze start --web-only`. Pages and two new tests
   are written (`startup_failure_code_test.go`, `service_tls_test.go`), never run.
   **Red:** `./le arch doctor-coverage check` refuses the new code, because no
   doctor check declares it. The intended answer is the last-stop record: write the
   refused start there as `RecordRefusedSchemaStop` does, and let the check that
   reads the record declare and report the code, so `ze doctor` names it after a
   failed start.

   The test edits are applied, and every unit is approved in the ledger of
   3e4c0971. Nothing has been compiled since they went in. Changing an approved
   test again needs a new verdict. Owed:
   - The hub tests on the Mac, by name (see package 5), and the bare build. Break to
     watch: drop `ErrWireMethodHeld` from `reportBuiltinDefect`, and both
     `wire_collision` cases go red.
   - The report's commands 1 to 6. Command 4 needs Linux.
   - Two comment edits the judge asked for: drop "deactivated server entry" from
     the comment of `TestCommitKeepsSessionListener`, and name the moved
     `TestCommitKeepsSessionListenerDeactivatedEntry` in `yang-config-design.md`.
   - Seen, not changed: a wire collision in `ze start --web-only` ends with
     `fix: ze show doctor`, which no daemon is left to answer.

   After 5 and 6, remove `2026-12-27-hub-tests-hidden-by-a-crash.md`.
7. **One reader of the data plane** (a68dc4029e13ab9e4, second report; judge
   aff232605927a0a1f). Approved. The commit must also remove the old test file the
   report names: until then the tests of the interface component do not compile.
   The hub's main file also holds another session's lines that call untracked
   files, so commit it by hunk or with those files. Then remove
   `08-plugin-dependencies-and-subsystems.md`.
8. **Dead code** (a270f71f33b021ec4). The agent removed tests with `sed` before a
   judge had approved them, against the rules. HEAD holds every original. Judge
   ab560c9e89950cc4e then approved 30 units and refused two. An agent answered both
   refusals and fixed the LDP defect the judge found; `T/report-package8.md` holds
   its files, breaks, owed commands and what a judge must decide. Nothing of it has
   been compiled or run.
   - `TestISISP2PIIHRoundTrip` compares against `tw` again. It owes a new verdict.
   - `TestShowFleetHealthOmitsUndeclaredDevice` proves the rule on the live handler.
     The deletion of `TestFleetHealthAggregation` owes a new verdict.
   - An LDP neighbor that sends a label above 20 bits now draws a fatal
     Notification. Before, Ze stored it, and a replay could lose the bindings of
     every neighbor. Still to fix or give an owner: a Label Mapping with no label is
     published as Explicit NULL.

   The commit body names one change: an external plugin schema that uses
   `ze:edit-shortcut` is now refused. The old SSH client shim does not compile until its
   file is removed. Run `./le yang glue update` first. Not done: the four
   functions the report kept, everything under the BGP component, and the NLRI JSON
   writers, which need the `deadcode` run. Found: the config-claims gate counts
   handler paths that only the dead Hub read.
9. **Small defects of the CI pages** (afc5424e9d2038a3e). Six fixes: a stale
   interface index, hidden editor warnings, API answers that lost data beside an
   error, a wrong validation code, the IPv6 next-hop hint, one refusal naming every
   bad peer. It owes two journal rows (text in the report), a judge for the test
   changes and about 31 `.ci` files, and `S/ai-chathistory-removal.patch` after a
   judge.

## Pages

| Page | What still holds it |
|---|---|
| `65-p1-fixes-ready-for-implementation.md` | Packages 1 and 4 |
| `25-lab-peers-latest-stable.md` | Package 1, then `./le lab pin check` |
| `39-residuals-of-closed-handovers.md` | Package 1. Then: `TestKernelPPPAdmissionDoctorEntry` expects causes joined by a newline (judge); the red walk of `TestDHCPv6AddressesWithoutDADOutcomeNotReadAsUnique`; a triage of `./le rfc check`; the handover-17 citation in spec-le-shared-build-launcher |
| `2026-12-09-reachability-audit-fixes.md` | Package 8 and what it left; a DHCPv6-PD interop criterion in spec-l2tp-ipv6-subscriber; 61 false reasons in the RFC 9915 extraction; its audit recipe moves to spec-reachability-from-ze-main |
| `2026-12-20-ci-green.md` | Package 9. Then `bgp-dynamic-range-address-group` (Ze now sends Cease / Connection Rejected; judge) and `group-definition-start` (needs accept, drop or continue) |
| `2026-12-19-ci-green-10.md` | The same, the web goldens, the `show system kernel-log` grammar finding, the five helper files of `TestNoPythonLeRemains`, the draft `policy-flush-persist` in QEMU. Its scratch folder is lost. Tell Thomas its five behaviour notices |
| `2026-12-21-website-comparisons-and-command-equivalents.md` | Published on 24 and 27 December. Owed: `show-rib-bgp-provider`, lint of the YANG contract checks, the browser tests, the GitHub website result |
| `2026-11-30-first-release-bgp-bmp-7.md` | The `bgp-protocol` feature run, which waits for Thomas |
| `2026-12-30-test-sleeps-and-pool-shards.md` | A quiet Mac, and Docker for its second item |

The triage reports behind this table: a4081ba9724745838, a0ba68574672e4be1,
a00892945019fc6c0 and ad6c00eb1f9455d4b.

## Questions for Thomas

1. Does a pushed config file win over a later commit on the device? Should a
   pushed config be undone automatically? Which dropped sessions count?
   (spec-pushed-config-boots-and-reverts; recommended: no, yes, only sessions the
   previous config also had and no operator closed.) Asked, not answered.
2. When may the `bgp-protocol` feature run have a quiet hour, or is it dropped?
   Asked, not answered.
3. May the plugin startup-stall spec be removed? An agent read the code: its
   behaviour landed in d12b6159a4, and its functional test (AC-7) was never
   written. Not asked yet.
4. The commands in `plan/records/host-leftovers-2026-12-30.md` are his to run.
