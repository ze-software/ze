## Handoff

**Spec:** none
**Branch:** main, in the shared main checkout
**Goal:** Finish the review and checks of the website's command equivalents and comparison pages.

Thomas has ordered no push and no publication of the site. He has not yet approved the rendered pages.

### Landed on local main

- `0a034d207d`: the audited command map (one Ze command for each entry), its configuration table, the reviewed BGP, IGP and network OS comparisons, and the versioned documentation.
- `ba5623a16d`: withdrawn pages also leave their earlier addresses.

The general system rows left the BGP page, and the Bonding and Containers answers were updated. The two code edits and their refusal tests from the earlier version of this note are in.

### Remaining

1. **Thomas's review of the rendered pages.** Apply what he asks for, then run one `./le site build` before any publication: the anomaly guide gained a paragraph after the build of 2026-12-22 06:12 UTC.
2. **49 configuration examples are not fully checked.** `./le site check` on the Mac refused them only because Docker's kernel lacks the features they use. They need the lab kernel, which is not in the Mac's cache: `./le setup docker host build arch arm64` (about thirty minutes, waiting for Thomas's yes), then `./le --name session test qemu docker-lab lab "site check" timeout 15m`.
3. **Two BGP table commands were never run on a live Ze:** `show rib | limit protocol bgp | candidates`, and the same with `limit exact <prefix>` before `candidates`.
4. **Tests not run on this work:** the browser tests, and `TestBuildRendersEveryPublishedRoute` since the last fixes. The full build of 2026-12-22 wrote all 1,205 pages.
5. **BIRD versions.** The IGP page and `docs/comparison.md` cover BIRD 2.19.2 and 3.3.2. The earlier version of this note says 2.20.1 and 3.4.1 are out; confirm that, then review the BIRD answers against them.
6. **The Project Status guide** (`docs/guide/status.md`) was held off the site because it was out of date. Not rechecked since.

The original audit files are only on the Linux server, in `tmp/command-equivalents-audit/`. Thomas ordered that folder kept.
