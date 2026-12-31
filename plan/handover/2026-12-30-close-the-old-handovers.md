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
2. When may the `bgp-protocol` feature run have a quiet hour, or is it dropped?
3. May the plugin startup-stall spec be removed? Its behaviour landed in d12b6159a4,
   and its functional test (AC-7) was never written.
4. `plan/records/host-leftovers-2026-12-30.md`: two folders are left on the server, a
   380 KB backup of 14 November and `tmp/access-close/`. May an agent compare the
   backup with main and remove both?
5. Rename `show system kernel-log` to `show system kernel log`? The grammar check
   refuses the hyphen beside `show system kernel`. Recommended: yes.
6. An appliance has accepted an update and switched slots, and has not rebooted.
   Should it refuse another update until the reboot, or undo the switch when the
   next one starts? Today the next one writes into the slot already chosen for the
   boot before its digest is checked, so unsigned bytes can stay there. It takes
   the update token of the device and a second, newer signed statement. This was
   read in `handleRoot` and `handleCommit` of the patched gokrazy updater and not
   run, and no spec owns it.
   Recommended: refuse. It is the smaller change, and it costs a second
   `--no-reboot` push before the reboot.

## Pages

| Page | What still holds it |
|---|---|
| `2026-12-21-website-comparisons-and-command-equivalents.md` | The site check and the browser tests, tied to the next weekly update by Thomas. Item 6 is done but for the lint of the YANG contract checks |
| `2026-11-30-first-release-bgp-bmp-7.md` | The `bgp-protocol` feature run (question 2) |
| `2026-12-30-test-sleeps-and-pool-shards.md` | A quiet Mac, and Docker for its second item |

## Left from the packages

- spec-rfcgate-2-deferred-unrun-interop-trees and spec-bgp-deferred-confederation-otc
  hold edits the tool refuses: neither has an "Existing Mechanisms" section. The
  journal page `unwired-feature` waits with the first.
- The one-owner-per-domain-fact umbrella can be removed once it has an independent
  review record.
- `TestNoPythonLeRemains` names one file, the `vppcard.sh` helper of the VPP work
  (fc0890d4cc). That work owns the answer.
- `./le lab pin check` lists newer releases than the lab images hold. Raising them
  needs Docker.
