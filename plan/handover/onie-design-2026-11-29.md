# Handover: ONIE spec set design (spec-onie-0), 2026-11-29

Written by the server session that took the work over from the Mac session
that stopped on its usage limit at 03:46. Thomas ordered a stop at about
12:00: no new agents; record where things stand; commit. This file is the
whole record: nothing in tmp/session/ or in any agent is assumed to survive.

## Where each spec stands

| Spec | State |
|------|-------|
| plan/post-release/features/spec-onie-3-installer.md | Design APPROVED by a judge at digest deeaf6832cb9. Three small points left for a later round (each edit re-opens the judgment): C-19 (a) carries the reformat answer on the build command while the on-device-installer.md reformat decision says "install command"; A-14 "Validated by" should name ls /sys/firmware/efi/efivars; how the installer lists candidate disks under ONIE is not stated |
| plan/post-release/features/spec-onie-1-hardware-model.md | Round 7 fixes in; not judged since. A split into child specs was started at about 11:33 (see "Work in flight") |
| plan/post-release/features/spec-onie-2-relative-partitions.md | Round 5 fixes in (bootcode constant 8192 with a vendorpatch check, checked-in retarget vectors, lone-boot KDD row, doctor row agrees, C-3 pre-release reading); not judged since. Split started at about 11:33 |
| plan/post-release/features/spec-appliance-perm-grows-at-install.md | Judge r5 REFUSED dfc05b3169ed on two points, to carry into whichever child owns them: (1) the doctor-and-health-checks.md "Persistent storage smaller than its disk" row must be departs (after phase 9 an update keeps the partition at its size, a third route the page does not name); (2) iso-installer.md "Traps" needs an agrees row, and an ISO update must also end through finishISOWrite (sync, partition-table reread, error on failure). Split started at about 11:33 |
| plan/post-release/features/spec-onie-0-umbrella.md | Not reworked yet; it follows its children (child list, D-rows, references to split specs) |

Judge verdict records live under tmp/spec-design/judged/ on the machine
where the judge ran; the Mac's are not on the server.

## Decisions the main thread made today (recorded in the specs)

- An update of a finished install (ISO, PXE, ONIE) writes boot, both root
  slots and the boot code only, and never mounts or grows the kept
  persistent partition, following on-device-installer.md's first decision
  row as written (perm-grows C-15). Growth runs after a whole image (first
  install, accepted reformat) and on request system storage grow.
- spec-onie-2's D-4 verdict no longer depends on ONIE's kernel version
  (onie-installer.md decision "The version of ONIE's own kernel does not
  matter to the design"); kernel versions appear only in R-16.
- C-3 / D-6: a device formatted before perm-grows phase 4 (no
  metadata_csum) counts as unusable; settled by the pre-release rule (no
  released device carries that format). See the open question below.

## Answered after the stop

- The citation rule: a spec cites a decision row by page and row and the tooling compares the text (committed in ai/META-DECISIONS.md, f0094d60b3). Owed next: change ./le spec design check and the documents derivation so a cited row is compared with the page instead of requiring its text quoted. Thomas (voice-transcribed): "But do not update the spec to use a new rule for references": the existing specs keep their quoted rows; they are not rewritten to the new citation form.
- The pure-Go exception (C-27 of spec-onie-3): yes. Written into the onie-installer.md "The ONIE installer is pure Go" decision row (the page is untracked, so the row is not yet at HEAD). Owed: spec-onie-3 records C-27 as decided and its departs row becomes agrees with the widened row, which re-opens its approval.

- Specs do not name the files their implementation changes (committed in ai/META-DECISIONS.md). Rules and tooling that contradict it, still to rewrite: plan/templates/TEMPLATE.md's Files to Modify and Files to Create sections; the design-documents derivation, which finds a spec's owed pages from the files it names; and the spec-edit hook, which makes an agent read every producer a spec names. Proposed to Thomas, not yet agreed: extend the rule to symbols, exact message strings and test names.

## Tooling change ordered at 13:10 (landed)

Thomas (voice-transcribed): "Update the tooling to make sure that we are consistent with the new rules" (the citation rule and the no-file-list rule). A strongest-tier read-only design agent was launched at 13:11 to answer, against the code, before any edit: (1) how a decision row is identified for a citation by page and row, stably, with an existing verbatim quote still accepted; (2) where a spec's owed pages come from once it names no files (the subsystems it changes, through their doors), and how existing specs with file lists are treated (accepted as they are: Thomas said the existing specs are not rewritten); (3) what the spec-edit gate in internal/le/hookruntime requires reading instead of every named producer, keeping the rule that every touched subsystem's door is read; (4) which TEMPLATE.md sections go and which check stops refusing; (5) what the judge reads; (6) the order of changes, owed tests by behaviour, and which agents can run in parallel. Its design is in plan/handover/spec-tooling-new-rules-design.md; its four questions for Thomas come before implementation. Surfaces: internal/le/spec/design (documents.go, check.go, judge.go, specfile.go, records.go), the hookruntime spec-edit gate (writeedit.go, specmechanisms.go), plan/templates/TEMPLATE.md, docs/contributing/spec-workflow.md, ai/skills/ze-spec.md, ai/skills/ze-design-judge.md. Design around uncommitted work in those areas: the judge-tooling change (owes lint), another session's Facts work in documents.go/check.go/specfile.go/spec-workflow.md, another session's specmechanisms.go edits, and the hook change that failed review. Then implementation in ze-work agents (development tier), tests run by the main thread, an independent review, and commits.

Landed on 2026-11-29 after Thomas answered the four questions (recorded in ai/META-DECISIONS.md, commits 13a85ae5bd, 0baad3ef5f, b66edaa89d): a spec declares the narrowest directories it changes under ## Subsystems changed; it still names the files it read and the tests it plans; the check owes one Design documents row per page and the design judge checks each decision row; no citation token. Tooling in b219c4b2cc, the fixture fix in b23d170353, templates, skills, rules and pages in the next commit. The design handover is removed, its items landed.

## Questions for Thomas, one at a time, in this order

Ruled on 2026-11-30 (voice-transcribed: "it can be done when we pick it, just make sure the umbrella say so"): the remaining ONIE design work (the reference repoints after the splits, the umbrella rework, judging the 13 split children and re-judging spec-onie-3, and the questions below) is done when the set is picked up for implementation, not before; spec-onie-0-umbrella.md, "Task", says so.

1. Split the large specs before more judging? The split was started on his
   order "fix the systems and fix the issue you identified" (reading stated
   to him: fix the tooling defects and split spec-onie-1, spec-onie-2 and
   perm-grows); confirm the result.
2. Release ordering: umbrella D-16 puts perm-grows after the first release,
   so a first-release image would ship without metadata_csum, and the C-3
   pre-release reading stops holding. Recommended: land perm-grows phase 4
   (metadata_csum in the persistent format) before the first release image.
3. Reboot fix (below): may it be tested and committed? He reserved that.
4. Commit the contract-document rule in ai/META-DECISIONS.md on its own?
   (recommended yes; still uncommitted).
5. Open spec choices: C-10/C-3 format on first use (recommended (a), the
   build formats); C-27 in spec-onie-3 (image build departs from the
   pure-Go rule for the Go toolchain and e2fsprogs, recommended (a));
   spec-onie-1 choice 3 MMC drivers (recommended (b), not named; option (a)
   adds the whole MMC subsystem to every amd64 image); choice 4 (BIOS
   version key, recommended (a)); C-7/C-8/C-9 in perm-grows; UEFI terms for
   the two source-restricted summaries (uefi-gpt, uefi-boot-variables).
6. Two rule-level causes of the token cost, to propose: every spec edit
   makes an agent read every file and door the spec touches; and each case
   is written five times (Data Flow, AC, test, risk, presentation).

## Uncommitted code, and what it still owes

| Change | Files | State |
|--------|-------|-------|
| Reboot on a daemon without BGP (request reboot answered "reboot not available") | cmd/ze/hub/main.go, drain.go, daemon_reboot_reactorless_test.go, docs/architecture/api/commands.md, hub-architecture.md | Written, never run. Thomas: tested and committed only on his word. Owed: ./le test unit pkg path cmd/ze/hub/ run 'TestReactorlessDaemonRebootReachesHostReboot\|TestDaemonRestartExitStatus\|TestRequestRebootStopRecordsCauseBeforeStop\|TestSSHLifecycleEndsServerWait\|TestDaemonRestartInfraUsesExistingGracefulStop'; red/green walk by removing the SetRebootFunc line in the !hasBGPBlock branch; ./le go lint run scope "cmd/ze/hub" |
| Appliance messages print ./ze-host appliance (kernelbuilder.HostDriver), 97 strings: COMMITTED 0300dd833c | internal/appliance/**, internal/le/build/hostdriver/hostdriver_test.go, two docs, ai/doors/appliance.md | Unit tests green, lint 0 issues, functional appliance 17/18 (crash-capture-ota-unaffected-qemu timed out at the 840 s suite budget, unrelated). Nine test changes approved by ze-test-judge (ledger tmp/commit-weakening-approved-e58bef54.md). Commit refused by ./le arch doctor-coverage check: the two doctor_checks.go Diagnostics for a missing installer kernel and a missing installer initrd carry no Fix; an agent was adding Fix at about 12:00. Commit subject: "appliance: print the host driver in every instruction" |
| Judge tooling: ./le spec design documents prints the exact read ranges before any verdict | internal/le/spec/design/judge.go, answers.go, actions.go, documents_reads_test.go, internal/le/doc/readrecord/parts_test.go, docs/contributing/spec-workflow.md, ai/skills/ze-design-judge.md | Unit tests green (2 packages). Lint not yet clean-run (it raced the hook edits). Another session has uncommitted Facts work in documents.go, check.go, specfile.go and spec-workflow.md that this sits on |
| Hook false refusals (derived-artifact substring match, tmp/spec-design mention read as a write, function definitions and literal array indexes in the identity walk, posttool gofmt git status after a read) | internal/le/hookruntime/derivednames.go (new), bash.go, ownerrecord.go, afterline.go, postbash.go and tests; three docs/contributing pages; plan/learned/HOOK-FRICTION.md | Unit run at 12:04: RED, two tests: TestCommandIsParsedOncePerHookCall ("one hook call parsed its command 2 times, want 1": the new word-based artifact match parses the line a second time) and TestReaderLiftableChecksAreTheReaderGuards ("preMaterializeDerived does not ask the reader set and is in the liftable set"). Both are the new code breaking existing contracts: fix the code, not the tests. SECURITY REVIEW at 12:10: NOT SAFE, five BLOCKERS, so never commit this change as it stands. ./le runs a build of HEAD, so the uncommitted hooks are not live. Each command below passes the new owner-record guard and writes under tmp/spec-design/: (1) $_ carries the path, `ls -d tmp/spec-design; rm -rf "$_"`; (2) read carries it, `read -r d <<< tmp/spec-design; rm -rf "$d"`; (3) the reader name is redefined on the line, `cat() { rm -f "$@"; }; cat tmp/spec-design/away.md`, likewise hash -p and a PATH= shim; (4) the output reaches a writer with no pipe: `> >(xargs rm)`, exec redirection, a temp file, a generated script. The cause is that ownerRecordWalk admits a statement because its command name is a reader, without asking what the rest of the line does; the reviewer recommends admitting a line that names the directory only when every other statement is a reader, an identity export or a plain ./le call. (5) afterline.go paramExpansionAssigns returns at a literal index without checking Slice/Exp, so `p=ZE_; echo "${x[0]:${p}AGENT_ID=7}"` assigns the identity. ISSUES: derivednames.go misses an unslashed holding directory (grep -rn X plan/release), a shorter glob, and a heredoc or -c word handed to a shell (the old text match caught them); spec-workflow.md and the bashOwnerRecord comment claim a reader passes "whatever else the line runs", which is false; an old gap in both versions: ownerRecordWord matches raw text, so tmp//spec-design, tmp/./spec-design and escaped or bracketed spellings pass. The postbash change itself was approved by ze-test-judge (row in tmp/commit-weakening-approved-e58bef54.md), and the .claude/hooks/README.md postBashGofmt row is stale for it. Also owes: an independent security review (started: can an agent now write tmp/spec-design or drop its identity?), a ze-test-judge verdict on TestPostBashGofmtNamesAFileOnlyThroughAWholeWord (started), ./le ai hooks unit (expect red only on a stale hookSourcesDigest, re-seal after review), lint. Do not commit before the review |

## Split of spec-onie-1 (done at about 12:12)

spec-onie-1 is five specs: hardware-model (kept path: model file format, decoder, registry, generic, model list/show, doctor check, console rule), model-in-appliance-config, runtime-fragment-reader, model-console-and-iso (holds the ./ze-host alignment and AC-15), shipped-models (the three model files, D-13, D-14, choices 3 and 4). 24 ACs and 40 tests before and after, AC ids unchanged. None judged. References still to update: spec-onie-0-umbrella.md (the set row, the driver change, the facts, init --model, step 1, S-15 to S-17, the order, the stale judge heading for spec-onie-1) and spec-onie-3-installer.md (Depends, the Dell model files now from shipped-models, R-10, Blast Radius, phase files); editing spec-onie-3 re-opens its approval.

## Split of perm-grows (done at about 12:15)

spec-appliance-perm-grows-at-install.md is three specs: the kept path is growth (D-5 write order, growth after a whole image, show host storage, doctor check move, request system storage grow, OTA proof; phases renumbered: old 5 to 4, old 6 to 5, old 8 to 6); spec-appliance-perm-format.md (metadata_csum and the format, required e2fsck, the lab image format D-4, the initrd cache key; old phase 4 is its phase 3, old 7 its phase 4); spec-appliance-perm-kept-on-reinstall.md (old phase 9: judgment, update, ze.reformat, torn-primary repair, ONIE test). 27 ACs before and after (growth keeps AC-1 to AC-6, AC-8/11/12/13/15 become 7 to 11; format takes AC-7/9/10/14 as 1 to 4; reinstall takes AC-16 to AC-27 as 1 to 12). Judge r5's two findings are carried into reinstall. None judged. The split saved little: 118, 119 and 133 KB (370 KB against 387 KB), because the tooling's derivation makes each child quote the same decision rows verbatim (the four on-device-installer.md rows in all three). References to renumber in spec-onie-0, spec-onie-2 and its children, spec-onie-3, the container specs and plan/handover/42-container-support-implementation.md: "phase 4" becomes perm-format phase 3; "phase 5" growth phase 4; "phases 5 and 6" growth phases 4 and 5; "phase 9" perm-kept-on-reinstall; C-7 to C-9, C-11 to C-15, R-13 to R-17, A-21, A-22 are in reinstall; C-10 and D-4 in format; AC-14 is perm-format AC-4.

## Split of spec-onie-2 (done at about 12:19)

spec-onie-2 is five specs: spec-onie-2-relative-partitions.md (kept path, 111 KB: placement's six operations, judging a disk, a first install including over a lone boot partition, the marks, the copy and its write order, the ext4 checksum check, RFC gaps and ONIE x-2/x-4), spec-onie-4-update-in-place.md (75 KB: update in place, persistent judgment, typed refusal, reformat answer and mark, step 8), spec-onie-5-stopped-install-recovery.md (84 KB: torn primary, intermediate primary, AC-9 refusals, resume by mark, ONIE kernel and GRUB facts), spec-onie-6-relative-runtime.md (84 KB: gokrazy gpt/rootdev patch, boot-code retarget, bootcode, Grow by entry number; Data Flow steps 1 to 4), spec-onie-7-relocated-proof.md (52 KB: the installer-relocated QEMU proof and its .ci). 35 ACs, 52 unit rows, 8 assumptions, 16 risks, 15 unverified facts before and after; ids unchanged. Order: perm-format and growth phases, then onie-6, onie-2, onie-4, then perm-kept-on-reinstall; onie-5 and onie-7 after onie-4. Each of onie-2/4/5/6 closes only after its onie-7 leg passes (to confirm with Thomas). None judged. Total 407 KB, the same as before: each child quotes the four on-device-installer.md decision rows verbatim (onie-7 the twelve core-design.md rows), which is the tooling's derivation; a further cut of the ext4 checksum check out of onie-2 would save 25 KB but repoint rfc/short/linux-ext4-disk-layout.md gap notes. References to repoint are in spec-onie-0 (set table, order, runtime/bootcode lines to onie-6, step 8 and C-3 to onie-4, the stale onie-2 digest), spec-onie-3 (Depends; step 8 and the persistent judgment to onie-4; stop states, AC-9, AC-26/27, R-16, A-6 to onie-5; the proof to onie-7; runtime patch and boot code to onie-6) and the perm specs (Depends and the reused writer).

## What the splitting showed

Splitting by subject made each spec narrower but not smaller: 1.56 MB of specs became 1.55 MB. The size comes from the derivation that makes every spec whose files name a design page quote that page's decision rows in full, and from each case being written in several sections. The next lever is that rule, not more splitting: a child could cite a decision row by its page and row instead of quoting it, with the check comparing against the page. That is a change to the design-documents rule and goes to Thomas.

## Work in flight at the stop (agents left running, not killed)

Each writes only the files named; check them with git diff.

- Three split agents on spec-onie-1, spec-onie-2 and perm-grows: each keeps
  the original path as the first child and adds sibling child specs beside
  it; each must report an AC/test mapping with equal counts, and list the
  umbrella and sibling references to update. Unknown whether they finished.
- Doctor Fix agent, hook review and postbash test judge: finished (above).
- Found by the doctor agent, not fixed: checkKernelArtifact drops the registry read error and reports "installer kernel not found" when doctor runs outside the source tree; other diagnostics in doctor_checks.go still carry no Fix (the coverage gate judges only changed lines).

## Tooling and hook defects met today

- Fixed above: documents printed no read ranges; a trial verdict got
  recorded; four Bash hook false refusals; posttool gofmt timeouts.
- Not fixed: a PreToolUse hook timed out on an Edit of a tmp/session file
  and on a subagent's first edits of plan/ specs; the cause was not found
  in hookruntime (candidates: the post-edit invalidation lock wait of 45 s,
  launcher start under load).
- Two judges asked opposite things of the same doctor page row (spec-onie-2
  r5: silent to agrees; perm-grows r5: agrees to departs).

## Scratch to remove once its spec is judged

tmp/session/2026-11-29-103048/scratch/linux-src/ and doc-check-all.txt
(kernel sources fetched for spec-onie-3), and on the Mac
tmp/session/2026-11-28-171905/scratch/ and tmp/session/2026-11-29-002721/scratch/.
