# Close the old handovers

On 2026-12-30 Thomas was shown the 14 handover pages nobody worked on, and
ordered: "can you work on these we need to close them". No spec owns this. He has
not ordered a push, and said not to start Docker.

## RESUME HERE

State on 2026-12-31. All nine packages of this work are committed. What is left is
"In hand", then "Pages". Remove this page when both are empty and the questions are
answered or recorded in the spec they belong to.

- Commit namespace: `session 3e4c0971`. The approve command of a judge writes to the
  main thread's namespace, which is the one of the last `./le commit create`.
- Board name: `hand14-claude` (`./le coord report`).
- D is `tmp/session/2026-12-30-191225/scratch`. The triage reports of the pages are
  `tmp/session/2026-12-30-140846/scratch/reports/<id>-1.md`, with the ids
  a0ba68574672e4be1 (2026-12-09), a00892945019fc6c0 (both CI pages),
  ad6c00eb1f9455d4b (39, bgp-bmp) and a4081ba9724745838 (website).
- A judge wants staged disclosure: the units and their sources first, the diff
  second, the code and the reasons last (`ai/skills/ze-test-judge.md`).
- The server tests committed `main` plus a patch. `~/tmp/hand14-l2.sh` and
  `~/tmp/hand14-dyn.sh` are the working scripts, started through
  `./le coord host run host claude agent hand14-claude purpose "<text>" command bash <script>`.

## In hand

| Work | State |
|---|---|
| 19 tests rewritten without a shell, as drafts under `test/draft/` (the files newer than 2026-12-31 04:30 there), plus the older draft `policy/policy-flush-persist` | First server run: 10 of 20 pass (`D/sh19/`). Ten were corrected and wait for a server slot: `~/tmp/hand14-fix10.sh`, log `D/server-both.log` (one job runs `hand14-grp.sh` first, then this), results in `~/tmp/hand14-fix10-logs/` on the server. Its `ipsec-arrives-later-showlog` MUST fail: it exists to print the initiator's log. When green: `mv` each draft to its suite, run `TestNoPythonLeRemains` and `TestRepositoryConfigsValidate`, commit |
| Judge `a9c50f96b669f02ea` | Stage 1 is back for `ipsec-local-address-arrives-later`, `vpp-numa-doctor`, the two `country-start-*` tests and `asn-lookup-absent`. Send stage 2: the drafts, the logs of the run, and for the VPP test doctor's full answer |
| Firewall finding for a held table: it names the source owner's commands (`PartialSource.Fix`) when the registries of a country group are not written | Code, unit tests and lint done. `~/tmp/hand14-last4.sh`, log `D/server-last4.log`, proves it with `country-start-without-files` beside the other three drafts that failed the second run. Commit after it |
| `docs/architecture/testing/ci-format.md` | Five rows added for shell-free forms. Commit with the tests. `./le doc check all` is red, and no line of it names this page |

## Pages

| Page | What still holds it |
|---|---|
| `2026-12-19-ci-green-10.md` | The 19 tests and `policy-flush-persist`, above, and the name of `show system kernel-log` (question 5). The web goldens pass, and Thomas has the five notices |
| `2026-12-21-website-comparisons-and-command-equivalents.md` | The site check and the browser tests, tied to the next weekly update by Thomas. Item 6 is done but for the lint of the YANG contract checks |
| `2026-11-30-first-release-bgp-bmp-7.md` | The `bgp-protocol` feature run (question 2) |
| `2026-12-30-test-sleeps-and-pool-shards.md` | A quiet Mac, and Docker for its second item |

## Left from the packages

- spec-rfcgate-2-deferred-unrun-interop-trees and spec-bgp-deferred-confederation-otc
  hold edits the tool refuses: neither has an "Existing Mechanisms" section. The
  journal page `unwired-feature` waits with the first.
- The one-owner-per-domain-fact umbrella can be removed once it has an independent
  review record.
- Security, no owner yet: after a switch and before the reboot, a holder of a second
  signed statement can overwrite the chosen root slot of an appliance with unsigned
  bytes, because `/update/root` writes before it checks.
- `./le lab pin check` lists newer releases than the lab images hold. Raising them
  needs Docker.

## Committed

| Commit | What |
|---|---|
| a0776cc0e4, fa97611580, 6c7be39f3f, 580e42e7fd, 3505f8e9ce | The listener on `::`, the signed appliance update, the planning edits, the RFC review owner, package 3 |
| 216ba48243 | Packages 5 and 6: the open looking glass is refused, a failed start names its cause. The drain passed 50 runs on Linux |
| cc3fbc3029, 8ce87cb00b | Package 8: dead code, and bad LDP labels are refused |
| 0f40dba6ca | Package 7: one reader of the data plane |
| ee2228c26b | Package 9: six defects found while CI was red |

## Questions for Thomas

1. Does a pushed config file win over a later commit on the device? Should a
   pushed config be undone automatically? Which dropped sessions count?
   (spec-pushed-config-boots-and-reverts; recommended: no, yes, only sessions the
   previous config also had and no operator closed.)
2. When may the `bgp-protocol` feature run have a quiet hour, or is it dropped?
3. May the plugin startup-stall spec be removed? Its behaviour landed in d12b6159a4,
   and its functional test (AC-7) was never written.
4. `plan/records/host-leftovers-2026-12-30.md`: two folders are left on the server, a
   380 KB backup of 14 November and `tmp/access-close/`. May an agent compare the
   backup with main and remove both?
5. Rename `show system kernel-log` to `show system kernel log`? The grammar check
   refuses the hyphen beside `show system kernel`. Recommended: yes.
