## Handoff

**Spec:** none
**Branch:** main, in the shared main checkout
**Goal:** Finish the review and checks of the website's command equivalents and comparison pages.

On 2026-12-22 Thomas looked at the rendered pages and said "The website looks okay", then "once the website is updated, you can publish it". Asked whether to push `main` as well when the site is ready, after the pre-push check, he answered "lgtm".

Later that day he said "we will rebuild the site for the weekly update until then it can stay as it is". The rebuild, the site check and the publication therefore belong to the next weekly update (`ze-weekly-update`). The agent's reading is that the push of `main` he agreed to, which was tied to the publication, waits with them.

The site build reads the working tree, so it waits until no page describes uncommitted code. On 2026-12-22 that meant three changes of the IS-IS session (management logins, RADIUS and TACACS+ servers that stop answering, the disk installer) and Teraplane's router-id change.

### Landed on local main

- `0a034d207d`: the audited command map (one Ze command for each entry), its configuration table, the reviewed BGP, IGP and network OS comparisons, and the versioned documentation.
- `ba5623a16d`: withdrawn pages also leave their earlier addresses.

The general system rows left the BGP page, and the Bonding and Containers answers were updated. The two code edits and their refusal tests from the earlier version of this note are in.

### Remaining

1. **One more `./le site build` before any publication.** The guides gained text after the build of 2026-12-22 06:12 UTC, which is the one Thomas looked at.
2. **49 configuration examples are not fully checked.** `./le site check` on the Mac refused them only because Docker's kernel lacks the features they use. A run on the `claude` server, of `0e0d609be9`, stopped before the examples on a link to the ignored `AGENTS.md` in `docs/ai-development.md`. Thomas wants the site built on the Mac, so the check runs there too, in the lab kernel that `./le setup docker host build arch arm64` builds. Once that link's correction is committed, run `./le site build`, then `./le test qemu docker-lab lab "site check" timeout 15m`.
3. **Tests without a result:** the browser tests from the router lab on. The run of 2026-12-22 reached its 20-minute limit there, on a loaded machine. The browser tests before them pass, and so does the website package except four nightly download tests, which need LLVM and the Mac has none.
4. **The review date of the network OS comparison** (line 2 of `website/data/comparisons/nos.json`) must read 2026-12-22 once the gNMI answer dated that day is committed. The site build refuses the page otherwise. Both edits are in the checkout, uncommitted, and belong in one commit.
5. **The website tests that failed on GitHub at `957949c8d0`** (run 50958645791) pass in the checkout since 2026-12-22, on a Mac. That commit held only part of the change to versioned addresses and full command syntax. `TestPublishedComparisonEvidence` reads the published site, so it stays red on GitHub until the site is published.
6. **Two checks owed at the push.** The full lint of `internal/le/doc/yangcontract` (changed in `e42e4090df`) has no answer: it stopped twice because other sessions changed files it depends on. `./le push check` covers it. The BGP commands test, `test/plugin/show-rib-bgp-provider.ci`, passed 80 of 80 runs under load as a draft and has not run from its final place: `./le test bgp plugin --pattern show-rib-bgp-provider`.
7. **Publication order.** Refresh the statistics, build, check the site, run `./le push check`, tell the session that repairs GitHub CI (`plan/handover/2026-12-20-ci-green.md`), push `main` once, publish, confirm the deployment, and send Thomas links to the changed pages.

The original audit files are only on the Linux server, in `tmp/command-equivalents-audit/`. Thomas ordered that folder kept.
