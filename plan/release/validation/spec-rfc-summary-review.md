# Spec: rfc-summary-review

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | docs |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | The `Support area` of a summary is published, and its requirement rows feed the published conformance figures, so a wrong summary is a wrong support claim. The first 47 reviews also found shipped BGP, PPPoE, RADIUS and NTP defects that no gate had found. AC-1 and AC-3 are owed before the first release. AC-2, AC-4 and AC-5 may wait until after it: no release profile requires those summaries, and the gaps are absent features |
| RFC gaps | RFC8654-4-5, RFC7311-3.4.1-5, RFC7311-3.4.2-1, RFC3579-4.3.6-3, RFC3579-4.3.6-4, RFC3579-4.3.6-5 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Thomas's order, as `plan/handover/rfc-summary-review.md` recorded it on
2026-12-22: "review the RFC summaries in `standards/rfc/short/` and correct what
is wrong." The same record adds: "The gates check the requirement rows and
nothing checks the prose around them. Commit after each batch, only that batch's
files, and do not push."

This spec owns what is left of that order. It replaces the handover page.

### Reviewed

These 47 summaries were reviewed whole and corrected by 2026-12-25. The
corrections are committed (`19522b471a`, `ab5695fc31` and later commits).

rfc1570, rfc1661, rfc2385, rfc2545, rfc2548, rfc2867, rfc2868, rfc2918, rfc3145,
rfc3579, rfc4034, rfc4035, rfc4271, rfc4360, rfc4486, rfc4638, rfc4724, rfc4760,
rfc5082, rfc5492, rfc5549, rfc5905, rfc5925, rfc6286, rfc6608, rfc6793, rfc6911,
rfc7311, rfc7313, rfc7383, rfc7606, rfc7607, rfc7634, rfc7911, rfc8031, rfc8106,
rfc8203, rfc8212, rfc8654, rfc8950, rfc9003, rfc9072, rfc9370, rfc9494, rfc9582,
rfc9687, rfc9774.

### Remaining

Every tracked summary (`git ls-files standards/rfc/short`) that is not in the
list above. RFC 4632 is one of them: its summary was written on 2026-12-23 and
nobody has reviewed it. A reviewed stem is added to the list above in the commit
that carries its corrections, so this section never needs a list of its own.

### Order of work

1. rfc4632, the one `| Support | bgp-core |` summary left.
2. The summaries whose `Use cases` row names a profile with `Release` set to
   `yes` (`standards/rfc/profiles/`), in the order `./le rfc next` favors.
3. The other RFC summaries, in the order `./le rfc next` favors.
4. The Internet-Drafts and the contracts that are not RFCs.

### Standing limits

- Reviewers are `ze-read` agents and editors are `ze-work` agents, both on the
  development tier. The main session checks each finding at its source before it
  accepts it.
- Agents run no test, build or `./le rfc check`. The main session runs them, one
  at a time.
- No advisor tool, no worktree, no `./le verify`.
- Run `git status --short standards` before each batch, and leave alone a file
  another session is changing.
- Never renumber or reuse a requirement id. A changed row, tag or claim
  refreshes its proof and audit record in the same commit. An audit verdict
  comes from an agent that did not write the change.
- When the summary is right and Ze is wrong, the summary keeps the RFC's
  requirement. A small defect is fixed with its test. A big one gets one
  `plan/journal/` row owned by the spec that will fix it.
- Commit after each batch, only that batch's files. Do not push.

### Reviewer brief

Each reviewer reads this section, and its prompt names the RFC.

Read `ai/rules/rfc-compliance.md`, `ai/rules/rfc-conformance.md`,
`ai/skills/ze-rfc.md`, `ai/skills/ze-rfc-audit.md`, the subsystem `README.md`
and its primary design page. Consult the matching sections of
`docs/contributing/rfc-conformance-gates.md` when judging an annotation.
Then check every statement in the summary, the prose included:

1. Against the RFC text in `standards/rfc/full/` (drafts:
   `standards/rfc/drafts/`), never from memory: quotes, section numbers, field
   sizes, diagrams, constants and levels. Check the errata at
   `https://www.rfc-editor.org/errata/rfc<number>` and every RFC that updates or
   replaces it (`standards/rfc/graph.tsv`).
2. For missing obligations, including lowercase and plain wording that a keyword
   search misses.
3. What it says Ze does, against the function that does it: the real default,
   and whether each named function, file and setting exists. A line number
   becomes a function name.
4. What it says about BIRD, FRR or another implementation, against its source.
   FRR 10.5.3 is `~/Code/github.com/FRRouting/frr`. BIRD is
   `~/Code/gitlab.nic.cz/labs/bird`: its working tree is 2.19.0, and BIRD 3.2.1
   is read with `git show v3.2:<path>`. These are the versions of 2026-12-22;
   the interop labs run newer ones, so compare with the lab's version first.
   Name the function and version. A claim that cannot be confirmed is removed.
5. Every named test: it exists, and it proves what the summary says under the
   configuration the summary names. Compare its `RFC requirement:` comment with
   what the test asserts: a comment that claims more is a finding.
6. Each annotation: whether its reason is true in every case it covers.
7. The Meta table, above all `Support area`, which is published and must claim
   no more than the evidence supports.
8. Agreement with itself and with its files under `standards/rfc/extraction/`,
   `standards/rfc/audit/`, `standards/rfc/corrections/` and
   `standards/rfc/discrimination/`.
9. For each mistake found: whether `docs/` or a code comment repeats it. Watch
   for a statement true in one situation and written as always true, and for an
   obligation credited to the wrong RFC. The review of RFC 6286 on 2026-12-22,
   which led to this work, found both.

Report one entry per wrong statement: the statement quoted, where it is, the
kind (rfc-text, missing-obligation, ze-behaviour, other-implementation, test,
annotation, meta, self-contradiction, stale-reference), the evidence (an RFC
sentence with its section, or a file and function with the deciding line
quoted), and the exact corrected text. Mark each `confirmed` or `unsure`, and
say what would settle an unsure one. Report no style preference. List
separately each place where the summary is right and Ze is wrong, with the
input that shows it. End with what was checked and found right, in a few lines,
and what could not be checked. Finding nothing wrong is a valid result.

The reviewer reads the source of other implementations, so it never writes Ze
code, tests or YANG (clean-room rule, `ai/META-DECISIONS.md`).

### Owed runs

The reviewed work was committed with these runs outstanding. GitHub's nightly runs
of 2026-12-30 have since run most of them, at `693536b3d0`, which holds the four
commits: `evidence-nightly` 52735088875 (jobs `interop` and `docker-peers`) and
`qemu-nightly` 52748443256 (job `needs-linux`). The main session runs what is
left, one at a time. A red is diagnosed at its producer and fixed.

| # | Run | Owed by | Nightly of 2026-12-30 | Still owed |
|---|-----|---------|-----------------------|------------|
| 1 | `bgp-aggregate-withheld-from-contributor-frr` | `ab5695fc31` ("Not run: the Linux kernel discard test and the FRR scenario") | pass | The recorded red |
| 2 | `bgp-labeled-implicit-null-frr` | `docs/architecture/testing/interop.md` ("Not yet run") | FAIL: assertion 3 times out waiting for the received label of 10.203.0.0/24 | The repair, which `plan/release/validation/spec-interop-suite-red.md` owns, then the recorded red |
| 3 | `bgp-bfd-strict-admindown-speaker` | The review of 2026-12-22 | pass | The recorded red |
| 4 | `bgp-bfd-shutdown-lifted-speaker` | The review of 2026-12-22 | pass | The recorded red |
| 5 | `TestNetlinkIntegration_AggregateDiscardsBesideItsContributor` (`internal/plugins/fib/kernel`) | `ab5695fc31` | Not among the four failed tests of its package. The log does not list passes or skips, and the test can skip | A verbose Linux run that shows it passed |
| 6 | L2TP and PPPoE that cannot start: `internal/component/l2tp`, `internal/component/l2tp/pppoe`, `internal/component/engine`, `cmd/ze/hub` | `0dcfbc3a9d` ("The Linux tests have not been run") | `pppoe` ok. `l2tp` failed on `TestKernelPPPAdmissionDoctorEntry` alone. `cmd/ze/hub` failed on tests that are not of this commit's new files. `engine` is not in the log | A green Linux run of `internal/component/engine` and of the new tests of `cmd/ze/hub` (`bng_start_refused_test.go`, `bng_trial_revert_test.go`, `plugin_stop_order_test.go`) |
| 7 | The PPPoE client after LCP is open: `internal/component/l2tp/pppoeclient`, `internal/component/l2tp/ppp`, `internal/component/iface` | `73584279a1` ("The Linux run and the independent audit of the RFC rows are still owed") | `pppoeclient` and `ppp` ok. `iface` failed on three tests, none of them of the client | Nothing |
| 8 | The rest of the independent audit of `73584279a1` | `73584279a1` | - | The rfc1661 verdicts were judged again on 2026-12-29 and 2026-12-30. Still open: `RFC2516-7-3`, whose recorded verdict is `weak`, and the changed rows of rfc4638 and rfc1570, which have no verdict |
| 9 | `storage-ntp-restart` and `doctor-writable-paths` on Ze's own system | `d6cc1d42d3` ("both are unverified: its kernel is not built on this machine") | `storage-ntp-restart` passed in the guest. `doctor-writable-paths` was skipped, because the guest runs only the tests marked `needs-linux`. That guest runs Ze's kernel, not Ze's whole system | Both on Ze's own system |
| 10 | `TestNTPClientSyncsFromChrony` and `TestNTPClientRejectsUnsynchronisedChrony` (`internal/plugins/ntp`, build tag `docker`) | `d6cc1d42d3` ("Interop with chrony is therefore unverified") | The package is ok in `docker-peers`. Under the `docker` tag the two tests skip only on a host with no Docker, and that job has it (`internal/le/interoplab/labtest`) | Nothing |

The recorded red of rows 1 to 4: revert the behavior under test, rebuild the lab
image, watch the scenario fail, restore it (`ai/rules/testing.md`). One scenario
runs with `INTEROP_SCENARIO=<name> ./le test integration interop`. Row 2 needs
`mpls` in the Docker host's kernel, so on a Mac it runs with `./le test qemu
docker-lab lab 'test integration interop' env 'INTEROP_SCENARIO=<name>'`.

The interop page still says "Not yet run" of the scenarios of rows 1 and 2. Both
sentences are wrong now, and this spec corrects them.

### Gaps the review found that no other spec takes

Each was read again at its producer on 2026-12-30 and is still true. They are
absent features, so they wait until after the first release. No existing spec
changes the same mechanism, and this one names them so that they stay counted.

| Row | Producer | What is missing |
|-----|----------|-----------------|
| RFC8654-4-5 (SHOULD) | `buildFwdBody`, `refuseSplit` (`internal/component/bgp/reactor/forward_body.go`) | An UPDATE too big for a peer without extended messages is not sent, and the peer loses the route. Ze never tries first to drop the attributes RFC 7606 lets it discard |
| RFC7311-3.4.1-5 (SHOULD) | `applyAIGPSettings` (`internal/component/bgp/reactor/config_aigp.go`), `aigpOriginAllowed` (`session_aigp.go`) | `aigp originate` is a switch per session. No setting attaches AIGP to the routes of one IGP that Ze redistributes into BGP |
| RFC7311-3.4.2-1 (SHOULD) | `replayAIGP` (`internal/component/bgp/reactor/aigp_readvertise.go`) | An AIGP metric Ze originates is a fixed number. It follows no distance, so no change of distance sends a new UPDATE |
| RFC3579-4.3.6-3, RFC3579-4.3.6-4, RFC3579-4.3.6-5 (MUST) | `internal/component/l2tp/ppp`, whose methods are PAP, CHAP-MD5 and MS-CHAPv2 | The PPP access server never negotiates EAP. So it cannot offer EAP on every session, refuse a change from CHAP to EAP, or end the link when the RADIUS server rejects EAP |

The other gaps of the review have an owner:

| Gap | Owner |
|-----|-------|
| RFC7311-3.3-5, the AIGP default between members of a confederation | `plan/post-release/features/spec-bgp-deferred-confederation-otc.md`, AC-11 |
| RFC3579-4.2-1 to RFC3579-4.2-3, RADIUS over IPsec ESP | `plan/post-release/features/spec-radius-rfc3162-ipv6-attributes.md`, AC-3, AC-5 and AC-6 |
| RFC3579-4.3.4-1, one RADIUS secret shared by an EAP login and a PAP login | `plan/post-release/features/spec-radius-chap-eap-admin.md`, AC-7 |
| A PPPoE session left with only IPv6 after IPCP is rejected | `plan/post-release/features/spec-l2tp-remaining-proof-backlog.md`, AC-8 |
| No functional test of the MS-CHAPv2 refusal or of encryption policy 2 | The same spec, AC-9 and AC-10 |
| No FRR check of an IPv4 route with an IPv6 next hop over an IPv6 session | `plan/release/fixes/spec-bgp-update-nlri-mp-syntax.md`, Task |
| A static peer with `local ip auto` that opens no listener and says nothing | `plan/release/fixes/spec-bgp-dynamic-group-md5-listener.md`, AC-13 |

## Required Reading

- [ ] `ai/rules/rfc-compliance.md` and `ai/rules/rfc-conformance.md`
  → Constraint: a tag claims what its test asserts and nothing wider, and a changed tag carries a fresh discrimination record in the same commit.
- [ ] `ai/skills/ze-rfc.md` and `ai/skills/ze-rfc-audit.md`
- [ ] `docs/contributing/rfc-conformance-gates.md` - "The row quote", "The exclusion evidence ratchet", "Who implements the document", "What the ratchets cannot see"
  → Constraint: the gates compare rows, quotes and tags. None of them reads the prose around a row.
- [ ] `docs/architecture/testing/interop.md` - "Prove a scenario discriminates", and the rows of the four scenarios under Owed runs

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-30)
- [ ] `internal/component/bgp/reactor/forward_body.go` - `refuseSplit` counts and logs an UPDATE that does not fit, and the caller withdraws its routes. Nothing removes an attribute first
- [ ] `internal/component/bgp/reactor/config_aigp.go` - `applyAIGPSettings` reads `enabled`, `originate`, `link-metric` and `domain-as` of one session; `AIGPEnabled` defaults to on for internal sessions only
- [ ] `docs/architecture/testing/interop.md` - the rows of `bgp-aggregate-withheld-from-contributor-frr` and `bgp-labeled-implicit-null-frr` say "Not yet run", which the nightly runs made wrong

**Behavior to preserve:**
- Every permanent requirement id, tag, proof record and audit verdict that a correction does not touch.

**Behavior to change:**
- The wrong statements of the summaries, and the pages and comments that repeat them.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- One summary under `standards/rfc/short/`, with its RFC text

### Transformation Path
1. A reviewer reports each wrong statement with its evidence and the corrected text
2. The main session checks each finding at its source
3. An editor applies the accepted texts, and the main session refreshes the proofs and audits they stale
4. `./le rfc check` and `./le doc check all` pass over the batch, and it is committed

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Summary to public page | `./le rfc update` renders the Meta table | No |

### Integration Points
- `./le rfc next` - the order of work
- `./le rfc record`, `./le rfc audit-stamp`, `./le rfc check` - the proofs, the verdicts and the gate a correction meets

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | The 47 summaries stay correct after the commits that later changed their code | Several were judged again on 2026-12-29 and 2026-12-30 | At closure, read the git log of each reviewed summary for a change after its review that touched its prose | unvalidated |
| R-1 | A review finds product defects faster than they are fixed, and the batch never lands | A batch waits on code | Commit the summary's corrections alone; give each big defect one journal row and an owning spec | |
| R-2 | The working notes of the first review are lost. They are untracked, in `tmp/session/rfc-review-20261222/scratch/` | The directory is gone | Nothing here depends on them. They are only the detail behind the committed corrections | |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A corrected summary | → | `./le rfc check` over the committed tree | `./le rfc check` exits 0 for the batch's stems |
| Owed runs 1 to 4 | → | The checker each scenario registers in `internal/le/interoplab/bgp` | The four scenarios named in Owed runs |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | rfc4632 and every tracked summary whose `Use cases` row names a release profile | Each is in the Reviewed list. Every confirmed finding is corrected in the summary and in each page or comment that repeats it, and a commit carries it | A summary another session holds uncommitted waits for that session's commit |
| AC-2 | Every other tracked summary | The same as AC-1 | None: the order covers every summary |
| AC-3 | The "Still owed" cells of Owed runs | Each run has a green result, after a fix where it was red, and row 8 has `enforced` verdicts; rows 1 to 4 also have a recorded red; the interop page states the results | None |
| AC-4 | RFC8654-4-5, RFC7311-3.4.1-5 and RFC7311-3.4.2-1 | Each is implemented with tagged tests, or a feature spec of its own names it in `RFC gaps` | A gap may stay open in its own spec: a missing RFC feature can wait until after the first release |
| AC-5 | RFC3579-4.3.6-3 to RFC3579-4.3.6-5 | One feature spec for EAP on the PPP access server names the three rows in `RFC gaps`, or they are implemented with tagged tests | As AC-4 |
| AC-6 | A review that finds Ze wrong where the summary is right | The defect is fixed with its test, or one journal row records it and an open spec lists that row | None |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| The tests of each fix a review leads to | AC-6 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `storage-ntp-restart` (existing) | `test/plugin/storage-ntp-restart.ci` | The clock is restored from the saved time after a restart, on Ze's own system | |
| `doctor-writable-paths` (existing) | `test/ui/doctor-writable-paths.ci` | The doctor names a destination it cannot write, on Ze's own system | |

## Subsystems changed
- `standards/rfc/short` - the corrections
- `standards/rfc/audit` - verdicts a correction stales
- `docs/architecture/testing` - the two "Not yet run" rows

## Implementation Steps

1. Finish Owed runs, and correct the interop page.
2. Review rfc4632, then the release-profile summaries, a few per batch.
3. After the first release: the other summaries, then AC-4 and AC-5.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `rfc-extension-not-implemented.md` | 2026-12-30 | AIGP default between members of one confederation (held here until its confederation spec takes it) |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-6 all demonstrated
- [ ] Every item this spec did not do is a spec of its own, named here

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
