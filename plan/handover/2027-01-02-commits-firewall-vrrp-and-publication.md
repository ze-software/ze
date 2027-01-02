# Handover: commits, firewall, VRRP, and the publication (2027-01-02, 10:45)

**Spec:** `plan/release/fixes/spec-vrrp-follows-a-commit.md` (in-progress; release its claim in
the old session, then claim it)
**Branch:** `main`, in the main checkout
**Goal:** publish the website and the wiki, then build what Thomas ordered, in the order below.

His standing order is "You can continue your work, please." He said "update the website", "and
wiki", and "Let me know when you want me to push." He pushes himself: the push tool refuses an
agent.

The old session's notes are in
`tmp/session/2027-01-01-102146/state/session-state-iface-apply-on-device-appear-30af54ba-07f2-4da8-887c-e368ca6e257f.md`.
Read its end first. Its scripts and patches are in `tmp/session/2027-01-01-102146/scratch/`.

## Ask Thomas first

| Question | Recommendation | What the answer changes |
|----------|----------------|-------------------------|
| He decided that a commit succeeds only when its work is done. On 1 January he decided that a commit with a missing network card is accepted with a warning. Does the card stay an exception? | Yes, when the answer of the commit itself names the card | The MAC address work, and how VRRP treats a missing card |
| Do BGP filters keep changing before BGP, as today? | Yes | The update order cannot be built without it |
| After that one: do the other plugins that use a routing protocol stay where they are for now? | Yes | The same |
| A downloaded address list is missing at a start: load all rules with that list empty? He was told that a rule that lets people in by the list then lets nobody in | Yes | `spec-firewall-address-list-never-stored` |

## His new decision

`plan/records/ruling-a-commit-succeeds-only-when-its-work-is-done.md` has the question, his
words, and the places that break the rule today. A commit that cannot do a part of its work is
refused as a whole, puts everything back, and names **every** part that failed. Do not propose
"accept and warn" again.

So the VRRP spec does not close. VRRP starts its groups after the commit is accepted today
(`groupKeeper.applyCommit`). It has to start them inside the commit, as the last part, and a
failure refuses the commit. The way back can still cause a short change to the other router.
This needs the update order. Its design and the guide (`docs/guide/vrrp.md`, "When VPP refuses
a group") change with it.

## 1. Commit the fixes of the review "W3"

They are written and not committed. What each one cures is in the list below.

- Files: `internal/component/firewall/{engine.go,validate_interface_pattern.go,binding_test.go}`,
  `internal/component/iface/{register.go,backend_watch_test.go}`,
  `internal/plugins/vrrp/vpp/{driver.go,driver_groups_test.go}`, `docs/guide/firewall.md`,
  `docs/architecture/firewall/README.md`.
- In `register.go` only the line `clearMonitorFailure()` is ours. The other change is of Rex
  window 5. Commit it with `hunks`.
- `firewall/drift.go`, `drift_test.go` and `restore.go` are not ours.
- The tests run on the Linux server: `scratch/server-run11.out`. VRRP is green. Firewall, iface,
  the red proof for iface and lint were not read yet. Commit when all are green.
- What they cure: a router that started with a rule on `up*` refused every later commit; its
  warning could be lost or stay; `doctor-iface-monitor` stayed after a restart of the interface
  plugin; a VRRP group kept the state Active in the metrics after a restart of VPP.
- Not cured: the way back from `commit confirmed` that corrects such a rule.
  `spec-commit-return-is-never-refused` AC-6 owns it.

## 2. Publish

The shared tree compiles again (window 11 did it at about 10:40). Steps, one heavy job at a time:

1. Tell the coordinator (Rex window 1, block `49a1e0`) that the fixes of step 1 are committed. It
   asks the others to hold commits during the build, and says when to start.
2. Wiki: `./le site wiki check working-tree`. Correct what it refuses, in the `docs/` page too.
   Then `ZE_REPO_ROOT=../wiki ./le commit create subject "docs(wiki): sync wiki with 527db05846..efb54887e7 (374 commits)" body-file <scratch>/wiki-body.txt file-list <scratch>/wiki-files.txt`,
   and run the script. 61 files are changed there. The llms files are made already.
3. `./le site wiki update`, and commit `website/data/wiki.json`.
4. `./le site build` (about 4 minutes), then
   `./le test qemu docker-lab lab "site check" timeout 20m`. On the Mac alone, about 69 examples
   fail only because they need Linux. The build in `../gh-pages` now is of 09:55 and is too old.
5. Commit `../gh-pages` with `ZE_REPO_ROOT=../gh-pages ./le commit create replace subject "site: rebuild Pages artifact for 2027-01-02" body ... file-list ...`. Read the list first.
6. Send Thomas one message headed "Ready to push", with three commands in this order: `main`, the
   website, the wiki. `main` is first because the pages link to its commits. It also publishes the
   commits of other sessions. `./le commit push "<his words>"` prints the line for his terminal.
7. After his push, open <https://ze-software.net/>. The live VRRP guide says that a commit is
   accepted while VPP restarts. That is wrong, and this build corrects it.

## 3. The work that follows, in the order he approved

| | Spec (all in `plan/release/fixes/`) | State |
|---|---|---|
| Update order | `spec-refused-commit-changes-nothing-1-apply-order` | Design approved by the judge. The edits of today make that approval stale, so it needs a new judgement. Waits for his two answers, and for the session that owns `spec-commit-return-is-never-refused`, which holds the reload code of `internal/component/plugin/server` and `cmd/ze/hub`. Notes for the implementer: the state file, search "For the implementer" |
| VRRP inside the commit | `spec-vrrp-follows-a-commit` | The rest of it is built, tested and reviewed. Redesign the part above |
| Check first, then act | the same family, `-2`, `-3`, `-4` | Design |
| A card is its MAC address | `spec-iface-apply-on-device-appear` | Ready, not built. Also gives a late card its address on VPP |
| Cards off until their rules are in | `spec-cards-wait-for-their-rules`, `spec-listeners-open-on-a-waiting-card` | Design, and a skeleton |
| Only names of the configuration | `spec-interface-names-are-declared`, `spec-iface-resolution-across-the-plugin-boundary` | Skeleton |
| LDP loses changes of a commit | `spec-ldp-follows-a-commit` | Design, **not committed**, with its row in `plan/journal/policy-change-never-re-evaluates-what-it-admitted.md`. Its Subsystem must be `mpls` |

Two bullets in the Task of the update order spec (lines 46 and 47) still say that VRRP changes its
groups in the apply. The hook wants about 35 sources read before that edit.

Uncommitted VRRP closure files: the VRRP spec, the update order spec, and
`website/changes/fragments/vrrp-follows-a-commit.md`. Keep them. The fragment says that VPP no
longer refuses a commit for one group, and that changes with the new decision.

## Done today

Firewall rules follow their card: closed (`d54ee13a41`, `70a6b93456`). VRRP groups start with a
commit, follow their card, and move between Linux and VPP (`61ad871df2`, `3421b10ce0`,
`0755b01eae`). Proven on a real VPP v26.06 and against keepalived. Every commit up to
`0927fbf631` is on GitHub. Not tested: a PCI card that VPP takes whole.

## Traps

- Never take a fix out of a file in the shared checkout to see a test fail. The old session did,
  and wiped an edit of window 5. Do it in a worktree on the server `claude`.
- `./le test unit pkg path <dir> vet` checks the code and runs no test.
- In zsh, `$F` with several names is one word. Use an array.
- Heavy runs go to the server through `./le coord host`; copy `scratch/server-run11.sh`. Each run
  removes its own checkout. Open none when less than 6 GB is free there.
- A shell command that names a spec and also writes a file is refused. Split it.
- Two small gaps, rare and without an owner: `reconcileOnVPPEvent` never raises
  `doctor-iface-monitor`, and the worker for late VPP ports can still hang the close of that
  backend (`spec-vpp-link-follows-the-cable`, AC-20).
