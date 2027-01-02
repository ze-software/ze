# Handover: close the spec on weak RFC proofs

Written on 2 January 2027, because Thomas asked for it. He moves this work to a new session.

**Spec:** `plan/release/validation/spec-rfc-weak-verdict-proof-gaps.md`, in progress
**Branch:** `main`
**Goal:** close that spec. All its test work is done. Then, if Thomas says yes, fix the BGP fault that the work found.

## What Thomas asked for

He asked why some RFC tests could not be done right. He was told that some tests prove less than
they claim. He answered: "Okay, in the view of what you please improve this situation." Then he
confirmed, with "Correct.", that the weak tests are to be made stronger and not only listed.

## Status

**Done and committed.** Every phase, 1 to 22. List them with
`git log --grep 'Spec-work: rfc-weak-verdict-proof-gaps'`. Everything up to `11f77e4c50` is on
GitHub, pushed by another session. This session never pushed, and Thomas gave no order to push.

Product faults fixed on the way:

- an IKE response goes back to where its request came from
- a session resets on an EVPN route of a length that its format does not allow
- a VPN route of our own stays out of the VRF it came from

**In progress: the closure.** An independent agent began it with `ai/skills/ze-close.md` and was
stopped for this handover. Its report is `closure-report.md`, with drafts of both commit messages.

- Its first review found no fault in the product changes it read. It did not review the lab code.
- It wrote the departures into the spec, and corrected `docs/guide/ipsec.md` and `features/ikev2-engine.md`.
- It left three small points open: the Doc review of `features/bgp-protocol.md`, a test name in the spec that does not exist, and six directories missing from "Subsystems changed".
- The three stale verdicts it names as a blocker are judged again and committed in `7123691717`. A fresh `./le rfc check` has to confirm that.
- The spec has no Deliverables Checklist and no Security Review Checklist, and the skill stops without them. Have the closing agent add both. That is no question for Thomas.
- It did not reach the Goal Validation, most assumptions, the wiki search and the review record.

**Remaining:**

1. Read `closure-report.md`, then give the closure to one new `ze-work` agent. The author of the work must not review it.
2. Fix what its review finds.
3. Give each open item of `closure.md` an owner. `closure-report.md` proposes an existing spec for six of them, and no record for two. The one on VPP addresses probably needs a spec of its own. Two matter most: an override from the environment or the command line skips part of the configuration checks, and the next-hop check does not know the address of a VPP interface that has no Linux side.
4. Make the two closing commits. The second removes the spec, and this handover with it.
5. Clean up the files of this work in the scratch directory, and the spent commit scripts `tmp/commit-*86fee8c8*`.

## Waiting for Thomas

Ask these first. He has seen all three and answered none.

| Question | Recommendation |
|----------|----------------|
| May the session fix the BGP fault of `plan/release/fixes/spec-bgp-one-bad-route-drops-others.md`? One bad route can cost other neighbours their routes, or their session. It is proven: six tests turned red on the code of today. The spec is an outline, so he sees the design before any code | Yes, after the closure |
| Who takes `plan/release/fixes/spec-ipsec-vpp-decrypted-packet-outside-selectors.md`, on what an IPsec tunnel may carry on VPP? | The session that works on IPsec over VPP. Its handover is `2027-01-02-ipsec-after-the-restart.md` |
| Push? | His decision |

## Where things are

All of it is in this checkout, and only on this Mac. Delete nothing there before the closure.

| What | Path |
|------|------|
| What the closing agent did and found | `tmp/session/2027-01-01-102321/scratch/closure-report.md` |
| Text of the departures, wrong statements of the spec, open items | `tmp/session/2027-01-01-102321/scratch/closure.md` |
| Full log of the work. Read the last 60 lines | `tmp/session/2027-01-01-102321/state/session-state-rfc-weak-verdict-proof-gaps-e07b6073-29ed-420a-bd0a-b88bcab681ef.md` |
| Paths without a test, one file for each phase | `tmp/session/2027-01-01-102321/scratch/phase*/paths.md` |
| The tests that prove the BGP fault | `tmp/session/2027-01-01-102321/scratch/relaydrop/` |

## Known reds that are not ours

- `TestWriteUpdateBodySendsBridgeOriginatedSet`: commit `8089646c1f` made the counter it reads start at zero. The coordinator knows.
- `RFC4301-5.2-1` and `RFC4301-5.2-9`: stale verdicts after `ff99eabdd8`. The IPsec session has them in its handover.
- `./le doc wiring`: it names pages and files of other sessions only.
- The edits to `rfc4301` under `standards/rfc/` belong to another session.

## Traps

- `./le test unit pkg ... vet` checks the code and runs no test. Run the command twice, with and without `vet`.
- A hook refuses an edit of the spec until the pages and sources it cites have been read, about 50 pages. Do not work around it. The closing agent reads them.
- A hook also refuses to delete `scratch/relaydrop/relay_one_bad_route_test.go`. It is harmless there.
- An RFC-tagged test changes only with the approval of an independent `ze-test-judge`.

## First commands

```
git fetch && git rev-list --count HEAD..@{u}
./le spec claim spec-rfc-weak-verdict-proof-gaps.md
```

## Check at the end

```
./le rfc update
./le rfc check
./le doc wiring
```

Expected from `./le rfc check`: no row of this spec. It takes several minutes, so send its output to a file.
