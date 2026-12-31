# Close the old handovers

On 2026-12-30 Thomas was shown the 14 handover pages nobody worked on, and
ordered: "can you work on these we need to close them". No spec owns this. He has
not ordered a push, and said not to start Docker.

## RESUME HERE

State on 2026-12-31. Everything an agent could do without an answer or a condition
is committed. Eleven of the 14 pages are gone, both CI pages among them. What is
left is "Questions for Thomas" and "Pages". Remove this page when the questions are
answered or recorded in the spec they belong to, and each page below has its own
owner or is gone.

## Questions for Thomas

1. Does a pushed config file win over a later commit on the device? Should a
   pushed config be undone automatically? Which dropped sessions count?
   (spec-pushed-config-boots-and-reverts; recommended: no, yes, only sessions the
   previous config also had and no operator closed.)
   Explained to him on 2026-12-31 at his request; the answer is awaited.
2. May the 14 November backup and `tmp/access-close/` on the server be deleted
   (`plan/records/host-leftovers-2026-12-30.md`)? He asked to be told first. The
   backup was compared on 2026-12-31: every added line of its 155 files is in the
   history of main.

## Answered on 2026-12-31

| Answer | State |
|---|---|
| An appliance that accepted an update refuses another until it reboots | Done: 5a07f0b9d3, proven on Linux |
| Rename `show system kernel-log` to `show system kernel log`, with no alias | Done: caa101e775, 6ae180d2de, proven on Linux |
| Add the missing functional test of the startup-stall spec, then remove the spec | Done: fe03505dcc, ef45ff3545, 762a94411a, proven on Linux |
| The Linux server for the `bgp-protocol` feature run | In a shared slot, every plugin test and 6 of the 15 labs passed at c4ed95ce6d, then a lab step ran out of time on the loaded host. The run stops at its first failure and records nothing. The Antigravity controller (Rex window 1) was asked for one more exclusive window |

## Pages

| Page | What still holds it |
|---|---|
| `2026-12-21-website-comparisons-and-command-equivalents.md` | The site check and the browser tests, tied to the next weekly update by Thomas. Item 6 is done but for the lint of the YANG contract checks |
| `2026-11-30-first-release-bgp-bmp-7.md` | The `bgp-protocol` feature run (the table above) |
| `2026-12-30-test-sleeps-and-pool-shards.md` | A quiet Mac, and Docker for its second item |

## Left from the packages

- spec-rfcgate-2-deferred-unrun-interop-trees and spec-bgp-deferred-confederation-otc
  hold edits the tool refuses: neither has an "Existing Mechanisms" section. The
  journal page `unwired-feature` waits with the first.
- The one-owner-per-domain-fact umbrella can be removed once it has an independent
  review record.
- Two risks in the patched gokrazy updater, read on 2026-12-31 and not run.
  `/update/boot` (`ze appliance push` uses `bootonly`) replaces the boot files
  without putting the active root back, which its own comment says selects
  partition 2: on a device that runs from partition 3, that can change the next
  boot with no commit. After a testboot, the slot the updater writes can be the one
  that runs.
- The documentation guard refuses a script under `plan/` or `private/` whatever page
  names it, because its index takes no reference to those folders.
- `TestNoPythonLeRemains` names one file, the `vppcard.sh` helper of the VPP work
  (fc0890d4cc). That work owns the answer.
- `./le lab pin check` lists newer releases than the lab images hold. Raising them
  needs Docker.
