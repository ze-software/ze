## Handoff

**Spec:** none
**Branch:** main, in the shared main checkout
**Goal:** Finish the review and checks of the website's command equivalents and comparison pages.

On 2026-12-22 Thomas looked at the rendered pages and said "The website looks okay", then "once the website is updated, you can publish it". Asked whether to push `main` as well when the site is ready, after the pre-push check, he answered "lgtm".

The site build reads the working tree, so it waits until no page describes uncommitted code. On 2026-12-22 that meant three changes of the IS-IS session (management logins, RADIUS and TACACS+ servers that stop answering, the disk installer) and Teraplane's router-id change.

### Landed on local main

- `0a034d207d`: the audited command map (one Ze command for each entry), its configuration table, the reviewed BGP, IGP and network OS comparisons, and the versioned documentation.
- `ba5623a16d`: withdrawn pages also leave their earlier addresses.

The general system rows left the BGP page, and the Bonding and Containers answers were updated. The two code edits and their refusal tests from the earlier version of this note are in.

### Remaining

1. **One more `./le site build` before any publication.** The guides gained text after the build of 2026-12-22 06:12 UTC, which is the one Thomas looked at.
2. **49 configuration examples are not fully checked.** `./le site check` on the Mac refused them only because Docker's kernel lacks the features they use. A run on the `claude` server, of `0e0d609be9`, stopped before the examples on a link to the ignored `AGENTS.md` in `docs/ai-development.md`. Thomas wants the site built on the Mac, so the check runs there too, in the lab kernel that `./le setup docker host build arch arm64` builds. Once that link's correction is committed, run `./le site build`, then `./le test qemu docker-lab lab "site check" timeout 15m`.
3. **Two BGP table commands were never run on a live Ze:** `show rib | limit protocol bgp | candidates`, and the same with `limit exact <prefix>` before `candidates`.
4. **Tests not run on this work:** the browser tests, and `TestBuildRendersEveryPublishedRoute` since the last fixes. The full build of 2026-12-22 wrote all 1,205 pages.
5. **BIRD versions.** The pages cover BIRD 2.19.2 and 3.3.2, and say so. BIRD 2.20.1 and 3.4.1 came out on 2026-11-30. Their release notes, read on 2026-12-22, contradict no BIRD answer on the BGP or IGP page. `9dc08cea5f` moved the BIRD 3 answers to 3.4.1 after a recheck of its source; no answer changed. The BIRD 2 answers stay at 2.19.2.
6. **The Project Status guide** (`docs/guide/status.md`) stays off the site on purpose: the generated `reference/feature-status/` page replaces it (`internal/le/site/docs_test.go`). The guide itself is still out of date in the repository. For example, it calls OSPF a skeleton.

The original audit files are only on the Linux server, in `tmp/command-equivalents-audit/`. Thomas ordered that folder kept.
