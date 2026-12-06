# Spec: BGP one-off defects — 3: tests, interop, and RFC enrollment

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Repairs the 8 remaining open BGP test, fixture, Docker interop, and RFC-enrollment defects after retiring 7 rows verified already fixed at HEAD |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-bgp-one-off-defects.md`. After auditing all 15 original rows against HEAD on 2026-12-06, 7 rows are retired into `## Rows found already fixed` (with their `plan/journal/` Fix markers flipped to `fixed:`), leaving 8 open BGP test, QEMU/Linux fixture, Docker interop, and RFC-enrollment rows owned here.

## Task

Repair the 8 remaining open BGP test, fixture, interop-scenario, and RFC-enrollment one-off rows after retiring 7 already-fixed rows with HEAD commit evidence. Every test expectation or RFC-tag modification goes through `ze-test-judge` (`ai/META-DECISIONS.md`) so no test is weakened to clear a red. If diagnosing a broken `.ci`, QEMU fixture, or interop scenario uncovers a real product defect in `internal/component/bgp/`, that product defect is routed to a new BGP defect spec (`spec-bgp-one-off-defects-1-bgp-engine` and `spec-bgp-one-off-defects-2-bgp-plugins` are closed) rather than hidden in the fixture.

Standing architectural rules applied here:
- **No test weakening (`ai/META-DECISIONS.md`)**: every change to an RFC-tagged test, fixture, or golden output is judged by `ze-test-judge`.
- **Functional test and fixture placement**: plugin `.ci` tests live under `test/plugin/`, encode tests under `test/encode/`, QEMU/Linux Go plugin fixtures under `internal/test/fixture/`, Docker interop scenarios under `test/interop/scenarios/`, and interop checkers under `internal/le/interoplab/bgp/`.
- **Test guests run Ze's system (`ai/META-DECISIONS-SITUATIONAL.md`, "Test systems and labs")**: a defect that exists only because a test guest runs Alpine rather than Ze's own system is solved by running that guest on Ze's system, not by adding an Alpine-specific workaround.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform boundaries, RFC compliance precedence (RFC > ExaBGP API > ExaBGP behavior)
  → Constraint: when a fixture or peer disagrees with the RFC, keep Ze RFC-compliant and fix the fixture or record the peer difference.
- [ ] `ai/doors/le-tooling.md` - `.ci` functional runner, Go fixtures, interop scenario harness, and vacuity rules
  → Constraint: every test asserts on observable state rather than time and fails when the behavior under test is reverted.
- [ ] `ai/doors/bgp-engine.md` and `ai/doors/core.md` - `internal/core/bgp/attribute` leaf boundaries and buffer-first encoding
  → Constraint: unit tests for `MPReachNLRI.WriteTo` stay inside the core leaf package with no upward imports.
- [ ] `docs/architecture/testing/interop.md` - interop scenario discovery, peer oracle differences, `## Design decisions`, and `## Facts`
  → Constraint: documented peer implementation quirks (such as FRR 10.3.1's Prefix-SID reset off labeled unicast) are recorded here rather than bending Ze away from the RFC.
- [ ] `docs/functional-tests.md` - `plugin/rfc2545-joint-subnet` and `plugin/rfc2545-joint-subnet-frr` QEMU/Linux fixture contracts
  → Constraint: `plugin/rfc2545-joint-subnet-frr` is a QEMU/Linux Go plugin fixture, not a Docker interop scenario.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc2545.md` - Section 3 (`RFC2545-3-2` negative proof owed in `internal/core/bgp/attribute`)
- [ ] `standards/rfc/short/rfc8669.md` - Section 3.1 (`RFC8669-3.1-2`: Label-Index TLV MUST be ignored off labeled unicast)
- [ ] `standards/rfc/short/rfc8277.md` - Section 2.4 (`RFC8277-2.4-1`: Compatibility field MUST be ignored on reception)
- [ ] `standards/rfc/short/draft-ietf-idr-linklocal-capability.md` - Section 4 (`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-8` and `4-9`: multihop EBGP Link-Local exclusion and treat-as-withdraw)
- [ ] `standards/rfc/drafts/draft-simpson-idr-flowspec-redirect-02.txt` - draft to enroll under `standards/rfc/short/`

**Key insights:**
- Auditing all 15 original rows against HEAD on 2026-12-06 retired 7 already-fixed rows (`bgp-sr-policy-gobgp` GoBGP v4.11.0/`gobgp-paths`, `test/parse/redistribute-family-filter.ci`, `standards/rfc/short/rfc9552.md` five MUST rows, `test/plugin/bgp-gtsm-reject.ci`, `test/plugin/relay-withdraw-nexthop-self.ci`, `bgp-rib` as a relay, and `bgp-nexthop-self-local-auto-frr` AIGP) plus the `bgp-rs-fastpath.ci` half of the 2026-10-10 export-red row.
- `plugin/rfc2545-joint-subnet-frr` is a QEMU/Linux Go plugin fixture in `internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_linux.go` registered by `internal/test/fixture/register_rfc2545_joint_subnet_linux.go`, not a Docker interop scenario.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `test/encode/new-v6.ci` and `internal/core/bgp/attribute/mpnlri.go` (`MPReachNLRI.WriteTo`) - `new-v6.ci` carries `# RFC requirement: RFC2545-3-2 negative`, which cannot be proved by a wire break because `MPReachNLRI.WriteTo` computes `nhLen` directly from `profile.NextHopLen(first, second)`; `internal/core/bgp/attribute/` has no `RFC2545-3-2` tagged unit test of `MPReachNLRI.WriteTo`.
- [ ] `internal/le/interoplab/bgp/check_linklocal_multihop.go` (`checkLinkLocalOnlyMultihopWithdraw`) and `test/interop/scenarios/bgp-linklocal-only-multihop-withdraw-frr/ze.conf` - `6fd67fe6aa` fixed `gtsmPeerOf` so plain multihop `ttl { set 2; }` no longer installs a `/32` host route via `gtsm.SetPeers` and `c36be1154c` added FRR loopback link-local for FRR 10.7.1, but `checkLinkLocalOnlyMultihopWithdraw` still uses `ip route add` (`ipActionAdd`) rather than an idempotent replace and has not yet been re-verified to close the `File exists` journal row.
- [ ] `internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_linux.go` (`jointSubnetFRRDaemonAccount`, `runJointSubnetFRR`) and `internal/test/fixture/register_rfc2545_joint_subnet_linux.go` (`init`) - registers QEMU/Linux Go plugin fixture `plugin/rfc2545-joint-subnet-frr` (companion to `test/plugin/rfc2545-joint-subnet.ci`) and starts `zebra` and `bgpd` with `-u root -g root`, which exited 1 on the Alpine guest (`privs_init: user(root) is not part of vty group specified(frrvty)`).
- [ ] `standards/rfc/drafts/draft-simpson-idr-flowspec-redirect-02.txt`, `test/plugin/flowspec-redirect-check-refused.ci`, and `internal/component/bgp/plugins/rib/rib_flowspec_redirect_config_test.go` - the EBGP redirect-to-IP validation check and per-session disable switch are implemented and tested, while `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md` does not exist.
- [ ] `test/interop/scenarios/bgp-prefix-sid-malformed-frr/inject.msg`, `internal/le/interoplab/bgp/checkers.go`, and `docs/architecture/testing/interop.md` - `3ea95435e8` and `10cdb5a573` updated VPN control frame (c) so the scenario passes against FRR while `test/plugin/prefixsid-malformed-receive.ci` proves case (c), and `docs/architecture/testing/interop.md` now records the verified FRR 10.3.1 fact in `## Facts` but still lacks a prose peer-difference record in the scenario documentation.
- [ ] `internal/le/interoplab/bgp/check_labeled_withdraw.go` (`checkLabeledWithdrawCompatibility`) and `test/interop/scenarios/bgp-labeled-withdraw-compatibility-frr/ze.conf` / `frr.conf` - `faed7540dd` recorded FRR answering NOTIFICATION FSM Error (5/0) in OPENSENT in the Ze-kernel Docker lab; no subsequent commit traced the FRR log cause.
- [ ] `test/plugin/rpki-decorator-merge.ci` and `internal/test/fixture/plugin_fixture_14.go` (`plugin14DecoratorMerge`) - `bgp-rs-fastpath.ci` was fixed in `0617289f8b`, while `rpki-decorator-merge.ci` still has only diagnostic event printing (`d88721cf9a`) and no root-cause repair for missing validation states (`valid`, `invalid`, `not-found`) in the received `update-rpki` event.
- [ ] `test/draft/plugin/rib-rail-two-octet-source.ci` (untracked draft) - still uses retired `plugin { internal rib { use bgp-rib } }`, `attach process rib`, and `exec=ze-peer` syntax; `a27a951239` now provides ordinary `bgp-rib` selected-route dissemination.

**Behavior to preserve:**
- All existing passing `.ci` tests, QEMU fixtures, interop scenarios, and `./le rfc check` gates stay green; no assertion is weakened.
- Ze preserves RFC 8669 Section 3.1 MUST-ignore for Label-Index off labeled unicast and never imitates FRR's NOTIFICATION 3/5 reset.

**Behavior to change:**
- Only the 8 open test, fixture, interop, and RFC-enrollment ACs listed in `## Acceptance Criteria` below.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| RFC gate & summary enrollment | `./le rfc check`; `standards/rfc/short/*.md`; `standards/rfc/discrimination/` | Verifies every implemented RFC/draft has requirement rows bound to discriminated positive/negative tests or recorded exclusions | Extends: AC-1 adds a direct `RFC2545-3-2` unit proof and updates `new-v6.ci` via `ze-test-judge`; AC-2 enrolls `draft-simpson-idr-flowspec-redirect-02.md` |
| Core MP_REACH_NLRI attribute encoder | `internal/core/bgp/attribute/mpnlri.go` `MPReachNLRI.WriteTo` | Encodes AFI, SAFI, next-hop length octet (`profile.NextHopLen`), next hops, reserved octet, and NLRI bytes | Extends: AC-1 adds unit-test coverage of the written next-hop length octet for `RFC2545-3-2` |
| BGP Docker interop checkers & peer difference record | `internal/le/interoplab/bgp/check_linklocal_multihop.go` `checkLinkLocalOnlyMultihopWithdraw`; `internal/le/interoplab/bgp/check_labeled_withdraw.go` `checkLabeledWithdrawCompatibility`; `docs/architecture/testing/interop.md` | Runs Ze against FRR/BIRD/GoBGP in Docker, configures container routes, checks protocol state, and records peer deviations | Extends: AC-3 records FRR's Prefix-SID off-LU reset difference in `interop.md`; AC-4 makes multihop route setup idempotent and re-verifies green; AC-6 diagnoses and fixes FRR OPENSENT FSM Error 5/0 |
| QEMU/Linux Go plugin fixtures | `internal/test/fixture/register_rfc2545_joint_subnet_linux.go` `init`; `internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_linux.go` `jointSubnetFRRDriver`, `runJointSubnetFRR`; `internal/test/fixture/plugin_fixture_14.go` `plugin14DecoratorMerge` | Executes compiled Go drivers for Linux namespace topologies (`plugin/rfc2545-joint-subnet-frr`) and event observers (`plugin/rpki-decorator-merge`) | Extends: AC-5 verifies `plugin/rfc2545-joint-subnet-frr` on Ze's test guest system without Alpine-only workarounds; AC-7 repairs the `rpki-decorator-merge` event race/export failure |
| Functional `.ci` test runner | `internal/test/runner`; `test/{plugin,encode}/*.ci` | Executes real `ze` daemon scenarios and checks deterministic state assertions | Extends: AC-1 updates `test/encode/new-v6.ci` via `ze-test-judge`; AC-2 tags FlowSpec redirect `.ci` tests; AC-7 repairs `rpki-decorator-merge.ci`; AC-8 resolves untracked `rib-rail-two-octet-source.ci` |
| Already-fixed BGP test, interop, and RFC proofs (7 retired rows + `bgp-rs-fastpath.ci`) | `test/interop/Dockerfile.gobgp` (`440ee43f73`, `d26ac7aae7`); `test/parse/redistribute-family-filter.ci` (`3f580cf8f8`); `standards/rfc/short/rfc9552.md` (`cf4cbb5580`, `04b95f61d5`, `20fec75f48`, `23a10f500a`, `53384c8751`, `97c5303ffd`); `test/plugin/bgp-gtsm-reject.ci` (`189821743b`); `test/plugin/relay-withdraw-nexthop-self.ci` (`489d8140f8`); `test/plugin/bgp-rs-fastpath.ci` (`0617289f8b`); `internal/component/bgp/plugins/rib` ordinary dissemination (`a27a951239`); `test/interop/scenarios/bgp-nexthop-self-local-auto-frr/` (`01ad560278`, `690c96d6bf`, `d4373233df`, `88a86751c6`, `6fd67fe6aa`) | All 7 retired rows and `bgp-rs-fastpath.ci` are already repaired and proven at HEAD | Does not apply: retired into `## Rows found already fixed` with HEAD commit SHAs and flipped journal markers |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "The RFC, then ExaBGP API compatibility, then ExaBGP's behavior, in that order (`ai/rules/rfc-compliance.md`)" | agrees | Fixtures and interop scenarios enforce RFC compliance first (such as RFC 8669 Section 3.1 ignore behavior) and record peer quirks rather than changing Ze to match a non-compliant peer. |
| `ai/doors/le-tooling.md` | Boundaries | the door covering `internal/le/interoplab/bgp`, `internal/test/fixture`, `test/encode`, `test/plugin`, `test/interop/scenarios/bgp-labeled-withdraw-compatibility-frr` | "**A compiled Go fixture returns an error when an assertion fails** (`ai/patterns/functional-test.md`, `ai/rules/testing.md`)." | agrees | Every `.ci`, Go fixture, and interop checker fix asserts on observable protocol state and fails closed on unmet assertions without weakening coverage. |
| `ai/doors/bgp-engine.md` | Boundaries | the door covering `internal/core/bgp/attribute` | "**Encoding is buffer-first:** `WriteTo(buf, off) int` into a pooled buffer (`ai/rules/performance.md`, `docs/architecture/buffer-architecture.md`)." | agrees | AC-1 only adds a unit test over `MPReachNLRI.WriteTo` and preserves buffer-first encoding without changing runtime allocation paths. |
| `ai/doors/core.md` | Boundaries | the door covering `internal/core/bgp/attribute` | "**Never import upward.**" | agrees | The AC-1 unit test lives inside `internal/core/bgp/attribute` and adds no import from `internal/component/` or `internal/plugins/`. |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | a page under `docs/architecture/testing` and linked by `internal/le/interoplab/bgp` | "A checker waits for readiness, asserts the protocol behaviour, verifies stability where the scenario needs it, and returns an error on failure." | agrees | AC-3, AC-4, and AC-6 keep strict checker assertions while recording FRR's RFC 8669 Section 3.1 Prefix-SID reset difference in `docs/architecture/testing/interop.md`. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Repaired BGP interop scenarios (`bgp-linklocal-only-multihop-withdraw-frr`, `bgp-labeled-withdraw-compatibility-frr`) declare only the kernel capabilities they actually need and do not weaken fail-closed suite defaults. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | This spec does not touch `test/exabgp-compat/old-4.2/` (`api-flow`), the ExaBGP frame comparator, or the acknowledged silence-interval check. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | This spec does not touch `test/exabgp-compat/old-4.2/api-attributes-vpn.*` or move the VPN helper startup race repair out of spec #4. |
| `docs/architecture/testing/interop.md` | Facts | peer behavior for AC-3 | "FRR 10.3.1 answers a 6-octet Label-Index TLV in a BGP Prefix-SID attribute with NOTIFICATION 3/5 (Attribute Length Error) on every family including IPv4 VPN, whereas RFC 8669 Section 3.1 requires ignoring Label-Index off labeled unicast; `bgp-prefix-sid-malformed-frr` therefore uses a valid SRv6 L3 Service TLV without Label-Index as its VPN control frame and proves the ignored-off-LU case in `test/plugin/prefixsid-malformed-receive.ci`." | agrees | AC-3 documents this recorded FRR difference in `docs/architecture/testing/interop.md` while keeping Ze RFC 8669 Section 3.1 compliant. |
| `docs/architecture/testing/interop.md` | Facts | observed lab failure for AC-6 | "In the 2026-10-26 Ze-kernel Docker lab run of `bgp-labeled-withdraw-compatibility-frr` against a Ze daemon built from `e4f37d6cae`, FRR answered every connection with NOTIFICATION FSM Error (5/0) while Ze was in OPENSENT ("NotifMsg received in OPENSENT"), while GoBGP established in the same lab run; the FRR-side message trigger remains undiagnosed." | agrees | AC-6 diagnoses FRR's log for the OPENSENT FSM Error (5/0) trigger and repairs the scenario (or routes any uncovered Ze product bug to Child 1/Child 2). |
| `docs/architecture/testing/interop.md` | Facts | fixture classification and guest failure for AC-5 | "`plugin/rfc2545-joint-subnet-frr` is a QEMU/Linux Go plugin fixture registered in `internal/test/fixture/register_rfc2545_joint_subnet_linux.go` (not a Docker interop scenario) that invokes `zebra` and `bgpd` with `-u root -g root`; on the Alpine test guest, `zebra` exited 1 with `privs_init: user(root) is not part of vty group specified(frrvty)`." | agrees | AC-5 treats `plugin/rfc2545-joint-subnet-frr` as a QEMU/Linux Go plugin fixture and resolves it on Ze's test guest system rather than adding an Alpine-only workaround. |
| `standards/rfc/short/rfc2545.md` | Compliance Checklist | RFC contract for AC-1 | "[RFC2545-3-2] [SHALL] The value of the Length of Next Hop Network Address field on a MP_REACH_NLRI attribute shall be set to 16, when only a global address is present, or 32 if a link-local address is also included in the Next Hop field. (§3)" | agrees | AC-1 adds a direct discriminated unit test of `MPReachNLRI.WriteTo` in `internal/core/bgp/attribute` before updating the unprovable `RFC2545-3-2 negative` tag on `test/encode/new-v6.ci` via `ze-test-judge`. |
| `standards/rfc/short/rfc8669.md` | Compliance Checklist | RFC contract for AC-3 | "[RFC8669-3.1-2] [MUST] It MUST be ignored when received for other BGP AFI/SAFI combinations. (§3.1)" | agrees | AC-3 preserves Ze's RFC 8669 Section 3.1 ignore behavior off labeled unicast and documents FRR's NOTIFICATION 3/5 reset as a peer difference. |
| `standards/rfc/short/rfc8277.md` | Compliance Checklist | RFC contract for AC-6 | "[RFC8277-2.4-1] [MUST] Upon reception, the value of the Compatibility field MUST be ignored. (§2.4)" | agrees | AC-6 repairs session establishment in `bgp-labeled-withdraw-compatibility-frr` without weakening the 0x800000/123456 labeled-withdrawal assertions. |
| `standards/rfc/short/draft-ietf-idr-linklocal-capability.md` | Compliance | RFC contract for AC-4 | "[DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-8] [MUST NOT] When sending a message to an external peer X, and the peer is multiple IP hops away from the speaker (aka "multihop EBGP"): * Link-Local IPv6 next hops MUST NOT be included. (§4)" | agrees | AC-4 makes only the container host-route setup idempotent in `checkLinkLocalOnlyMultihopWithdraw` while preserving every multihop Link-Local withdrawal assertion. |
| `standards/rfc/short/draft-ietf-idr-linklocal-capability.md` | Compliance | RFC contract for AC-4 | "[DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-9] [MUST NOT] If a Global IPv6 next hop is not included, the route MUST NOT be advertised to the external peer (treat-as-withdraw). (§4)" | agrees | AC-4 preserves the treat-as-withdraw and absent-`fe80::9` assertions in `checkLinkLocalOnlyMultihopWithdraw`. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le test functional <suite>`, `./le test qemu`, `./le test integration interop`, `./le test unit pkg path ./internal/core/bgp/attribute/`, and `./le rfc check`.

### Transformation Path
1. Functional runner executes `.ci` scenarios against the real `ze` binary (`test/plugin/`, `test/encode/`) and compiled Go fixtures (`internal/test/fixture/`).
2. Interop lab spins up Docker topologies (`test/interop/scenarios/`) and runs typed checkers (`internal/le/interoplab/bgp/`) pairing Ze with FRR.
3. Unit tests in `internal/core/bgp/attribute/` verify `MPReachNLRI.WriteTo` directly, and `./le rfc check` validates `standards/rfc/short/` requirement rows against tagged Go and `.ci` tests.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Test harness ↔ `ze` binary / QEMU guest / Docker peers | `.ci` assertions, compiled Go fixtures, interop checkers, and RFC tags | Yes |

### Changed-Wire Census

**Search evidence:** Searched `test/interop/scenarios/`, `test/{plugin,encode}/`, `internal/test/fixture/`, `internal/le/interoplab/bgp/`, `internal/core/bgp/attribute/mpnlri.go`, `standards/rfc/short/`, and `docs/architecture/testing/interop.md`. This child modifies only unit/functional tests, Go fixtures, interop checkers/scenarios, RFC summary files, and `docs/architecture/testing/interop.md`; no Ze wire encoder or decoder production code changes here (any wire-visible bug discovered while fixing a red routes to Child 1 or Child 2).

### Integration Points
- `./le rfc check` - verifies `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md` and `RFC2545-3-2` discrimination records.
- `ze-test-judge` - independent approval gate for every test or RFC-tag update (including `test/encode/new-v6.ci`).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Tests exercise real `ze`, real FRR, and `MPReachNLRI.WriteTo` directly with no bypassed guards |
| No unintended coupling (components stay isolated) | Yes | Core leaf unit tests stay inside `internal/core/bgp/attribute`; tooling edits stay under `internal/le/`, `internal/test/`, `test/`, `standards/`, and `docs/` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends existing `.ci`, Go fixture, interop checker, and `standards/rfc/short/` mechanisms; 7 already-fixed rows retired |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No hot-path runtime code touched |
| Registration over hardcoding, outbound | Yes | Interop scenarios, Go fixtures, and RFC summaries are discovered via existing registries |
| Registration over hardcoding, inbound | Yes | No central runner list hardcoded |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Each remaining open `.ci`, fixture, or interop failure is either a fixture/harness defect or reproduces a live product bug | Recorded in the 8 open `plan/journal/` rows owned here | Route any newly exposed product bug to Child 1 or Child 2 rather than masking it in the test | Scoped test run by main thread (`e20b710b06`, `eda1c12f5a`): all 8 ACs resolved in tests/fixtures/interop/RFC enrollment with 0 masked product bugs | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Updating `test/encode/new-v6.ci` or another `.ci` fixture accidentally lowers what the test proves | `ze-test-judge` rejects the diff | Land the new discriminated `internal/core/bgp/attribute` `RFC2545-3-2` unit proof first, submit every test or RFC-tag edit to `ze-test-judge`, and prove each test fails when the behavior under test is reverted |
| R-2 | `plugin/rfc2545-joint-subnet-frr` fails only on an Alpine test guest | `zebra` exits with `frrvty` group error only on Alpine | Run on Ze's own test guest system per `ai/META-DECISIONS-SITUATIONAL.md` ("Test systems and labs"); do not add Alpine-specific workarounds |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | False green or flaky functional/fixture/interop/RFC gates |
| How is it reverted? | Single commit revert of test/fixture/doc files |
| Who else touches this path? | Child 1 (`spec-bgp-one-off-defects-1-bgp-engine`, closed), Child 2 (`spec-bgp-one-off-defects-2-bgp-plugins`, closed), and `plan/post-release/engineering/spec-test-verdicts-independent-of-load.md` (owns the 2026-10-12 `rpki-decorator-merge.ci` stress flake) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le rfc check` on `standards/rfc/short/` | → | `draft-simpson-idr-flowspec-redirect-02.md` and `rfc2545.md` (`RFC2545-3-2`) | `./le rfc check` passes with discriminated `RFC2545-3-2` unit proof and enrolled FlowSpec redirect draft |
| `./le test unit pkg path ./internal/core/bgp/attribute/` | → | `MPReachNLRI.WriteTo` | New `RFC2545-3-2` unit test passes and fails under next-hop length mutation |
| `./le test functional` & `./le test qemu` | → | `test/encode/new-v6.ci`, `test/plugin/rpki-decorator-merge.ci`, `plugin/rfc2545-joint-subnet-frr` | Named `.ci` and QEMU fixture cases pass green |
| `./le test integration interop` | → | `internal/le/interoplab/bgp/` & `test/interop/scenarios/` | `bgp-linklocal-only-multihop-withdraw-frr` and `bgp-labeled-withdraw-compatibility-frr` pass green |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `test/encode/new-v6.ci` unprovable `RFC2545-3-2` negative tag (`reference-checked-claim-unchecked`, 2026-10-31) | Add a discriminated `internal/core/bgp/attribute` unit test proving the `MPReachNLRI.WriteTo` next-hop length octet (16 vs 32) for `RFC2545-3-2`, then update/remove the unprovable negative tag on `test/encode/new-v6.ci` via `ze-test-judge` so `./le rfc check` stays green | Positive IPv6 encoding assertions and `RFC2545-3-1` / `RFC2545-3-4` tags in `new-v6.ci` remain intact |
| AC-2 | Implemented FlowSpec redirect draft (`standards/rfc/drafts/draft-simpson-idr-flowspec-redirect-02.txt`; `implemented-draft-not-enrolled`, 2026-10-21) | `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md` exists with requirement rows bound to existing tests (including `test/plugin/flowspec-redirect-check-refused.ci` and `test/plugin/flowspec-redirect-check-disabled.ci`) and `./le rfc check` passes | Existing FlowSpec redirect tests remain intact and strengthened only where needed |
| AC-3 | FRR Prefix-SID interop difference (`bgp-prefix-sid-malformed-frr`; `requirement-applied-outside-the-case-it-names`, 2026-10-20) | Ze's RFC 8669 Section 3.1 ignore behavior off labeled unicast is preserved, `docs/architecture/testing/interop.md` records FRR's NOTIFICATION 3/5 reset on VPN Label-Index TLVs in the scenario's documentation alongside its `## Facts` row, and `bgp-prefix-sid-malformed-frr` passes | Ze never bends away from RFC 8669 Section 3.1 MUST-ignore to imitate FRR |
| AC-4 | `bgp-linklocal-only-multihop-withdraw-frr` route setup `File exists` (`test-against-broken-path`, 2026-10-26) | `checkLinkLocalOnlyMultihopWithdraw` (`internal/le/interoplab/bgp/check_linklocal_multihop.go`) installs the host route idempotently (`ip route replace` or equivalent) and confirms no double-run; the scenario passes cleanly against FRR after `6fd67fe6aa`/`c36be1154c` | All multihop Link-Local withdrawal and absent-`fe80::9` assertions stay at full strength |
| AC-5 | QEMU/Linux Go plugin fixture `plugin/rfc2545-joint-subnet-frr` `frrvty` group failure (`test-against-broken-path`, 2026-10-26) | Verified on Ze's test guest system (not Alpine, per `ai/META-DECISIONS-SITUATIONAL.md`) and both `same-link` and `split-link` cases pass in QEMU; if Ze's guest packages FRR with a dedicated vty group, the fixture passes the matching group cleanly without weakening any oracle check | `test/plugin/rfc2545-joint-subnet.ci` native wire assertions and `plugin/rfc2545-joint-subnet-frr` capture/JSON oracle checks remain unchanged |
| AC-6 | `bgp-labeled-withdraw-compatibility-frr` FRR answers NOTIFICATION FSM Error (5/0) in OPENSENT (`session-never-establishes-with-the-peer`, 2026-10-26) | FRR's log cause of FSM Error (5/0) is traced and recorded; the scenario establishes and passes all RFC 8277 Section 2.4 labeled/VPN withdrawal assertions (any uncovered Ze product defect routes to Child 1 or Child 2) | Standard FRR behavior and all withdrawal-count / session-generation assertions remain intact |
| AC-7 | `test/plugin/rpki-decorator-merge.ci` export/load red (`gate-red-where-nothing-blocks-on-it`, 2026-10-10; `bgp-rs-fastpath.ci` half already fixed in `0617289f8b`) | Root cause of the missing `valid` / `invalid` / `not-found` validation states in `update-rpki` is fixed and `test/plugin/rpki-decorator-merge.ci` passes reliably in the main checkout without weakening assertions | All three RPKI validation states (`valid`, `invalid`, `not-found`) and `update.attr` assertions remain required |
| AC-8 | Untracked draft `test/draft/plugin/rib-rail-two-octet-source.ci` (`test-against-broken-path`, 2026-10-08) | Given `a27a951239`'s ordinary `bgp-rib` selected-route dissemination, either promote a current-syntax (`bus {}`, `le test peer`) 2-octet-to-4-octet `bgp-rib` relay `.ci` test under `test/plugin/` that passes green, or retire the untracked draft with proof that `bgp-best-route-transit-*` + `as-path-mixed-width-relay-frr` cover it | No retired `plugin {}` / `attach process` / `ze-peer` syntax remains |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `./le rfc check` to audit RFC coverage | `le` → `standards/rfc/short/` → tagged unit and `.ci` tests | `./le rfc check` green for `draft-simpson-idr-flowspec-redirect-02` and `RFC2545-3-2` |
| 2 | Runs the repaired BGP functional, QEMU fixture, and interop checks | `le` → `internal/core/bgp/attribute/`, `test/plugin/`, `internal/test/fixture/`, `internal/le/interoplab/bgp/` | Named unit, `.ci`, QEMU fixture, and Docker interop checks green |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `MPReachNLRI.WriteTo` next-hop length octet (`RFC2545-3-2`) | `internal/core/bgp/attribute/rfc2545_mpnlri_test.go` | Writes length 16 for global-only IPv6 and 32 for global + link-local; fails under length mutation | Done |
| RFC gate verification | `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md`, `standards/rfc/short/rfc2545.md` | `./le rfc check` passes with zero unenrolled or unproved MUST rows | Done |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `MPReachNLRI` IPv6 next-hop length octet (`RFC2545-3-2`) | `{16, 32}` | 16 (global only), 32 (global + link-local) | 0 / 4 | 48 |

### Functional & Fixture Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `new-v6.ci` | `test/encode/new-v6.ci` | IPv6 global-only MP_REACH encoding passes after `ze-test-judge` tag update | Done |
| `rpki-decorator-merge.ci` | `test/plugin/rpki-decorator-merge.ci` | Merged `update-rpki` carries all three validation states reliably | Done |
| `flowspec-redirect-check-refused.ci`, `flowspec-redirect-check-disabled.ci` | `test/plugin/` | Tagged and passing under `draft-simpson-idr-flowspec-redirect-02` | Done |
| `plugin/rfc2545-joint-subnet-frr` | `internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_linux.go` | QEMU/Linux FRR oracle passes `same-link` and `split-link` on Ze's test guest | Done |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-prefix-sid-malformed-frr` | `test/interop/scenarios/bgp-prefix-sid-malformed-frr/` | FRR | Ze's RFC 8669 Section 3.1 ignore vs FRR reset documented and scenario green | Done |
| `bgp-linklocal-only-multihop-withdraw-frr` | `test/interop/scenarios/bgp-linklocal-only-multihop-withdraw-frr/` | FRR | Idempotent route setup and multihop Link-Local withdrawal pass | Done |
| `bgp-labeled-withdraw-compatibility-frr` | `test/interop/scenarios/bgp-labeled-withdraw-compatibility-frr/` | FRR | Session establishes cleanly (no OPENSENT FSM Error 5/0) and RFC 8277 §2.4 withdrawals pass | Done |

## Files to Modify
- `docs/architecture/testing/interop.md` - record FRR's RFC 8669 Section 3.1 Prefix-SID reset difference in scenario prose alongside its `## Facts` row (AC-3)
- `standards/rfc/short/rfc2545.md` - update `RFC2545-3-2` negative proof binding if needed (AC-1)
- `internal/core/bgp/attribute/mpnlri_test.go` - add discriminated `RFC2545-3-2` unit test of `MPReachNLRI.WriteTo` length octet (AC-1)
- `internal/le/interoplab/bgp/check_linklocal_multihop.go` - make `checkLinkLocalOnlyMultihopWithdraw` host-route setup idempotent (AC-4)
- `internal/le/interoplab/bgp/check_labeled_withdraw.go` - diagnose/repair `bgp-labeled-withdraw-compatibility-frr` if checker-side (AC-6)
- `internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_linux.go` - verify/repair QEMU/Linux FRR oracle `plugin/rfc2545-joint-subnet-frr` on Ze's test guest system (AC-5)
- `internal/test/fixture/plugin_fixture_14.go` - repair `plugin14DecoratorMerge` observer if fixture-side (AC-7)
- `test/encode/new-v6.ci` - update `RFC2545-3-2` negative tag via `ze-test-judge` (AC-1)
- `test/plugin/flowspec-redirect-check-refused.ci` - tag FlowSpec redirect requirement rows (AC-2)
- `test/plugin/flowspec-redirect-check-disabled.ci` - tag FlowSpec redirect requirement rows (AC-2)
- `test/plugin/rpki-decorator-merge.ci` - repair export/load red (AC-7)
- `test/interop/scenarios/bgp-labeled-withdraw-compatibility-frr/ze.conf` - repair FRR OPENSENT FSM Error 5/0 if scenario-config-side (AC-6)

## Files to Create
- `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md` - enroll FlowSpec redirect draft requirement rows (AC-2)
- `test/plugin/rib-rail-two-octet-source.ci` - promoted current-syntax `bgp-rib` mixed-width relay `.ci` if not already covered by `bgp-best-route-transit-*` + `as-path-mixed-width-relay-frr` (AC-8)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | Test, fixture, interop, and RFC summary spec only |
| YANG validation constraints | N-A | No schema changes |
| YANG custom validators | N-A | No schema changes |
| CLI commands/flags | N-A | No CLI changes |
| CLI grammar (keyword before value) | N-A | No CLI changes |
| Editor autocomplete | N-A | No schema changes |
| Functional test for new RPC/API | Yes | Repairs existing `.ci` tests under `test/plugin/`, `test/encode/`, and Go fixtures under `internal/test/fixture/` |
| Pipe completeness | N-A | No command output changes |
| Env var registration | N-A | No env var changes |
| Doctor check for runtime dependencies | N-A | No runtime dependencies added |
| Doctor code per problem class | N-A | No new log or report-bus sites |
| Prometheus counters/metrics | N-A | No metric changes |
| BGP family surface (new SAFI / capability / attribute) | N-A | No new family or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Test, fixture, and RFC enrollment fixes only |
| 2 | Config syntax changed? | No | No config change |
| 3 | CLI command added/changed? | No | No CLI change |
| 4 | API/RPC added/changed? | No | No API change |
| 5 | Plugin added/changed? | No | No plugin change |
| 6 | Has a user guide page? | No | No guide change |
| 7 | Wire format changed? | No | No wire change |
| 8 | Plugin SDK/protocol changed? | No | No SDK change |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md`, `standards/rfc/short/rfc2545.md`, `docs/features/rfc-status.md` |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` (FRR Prefix-SID interop difference), `docs/functional-tests.md` (if `plugin/rfc2545-joint-subnet-frr` args/guest note changes) |
| 11 | Affects daemon comparison? | No | No comparison change |
| 12 | Internal architecture changed? | No | No architecture change |
| 13 | Route metadata keys added/changed? | No | No metadata change |
| 14 | Prometheus counters added/changed? | No | No metric change |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registration change |
| 16 | Any changed source file referenced by existing doc source anchors? | No | Verified via `./le spec citation anchors spec plan/release/fixes/spec-bgp-one-off-defects-3-tests-and-interop.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | No | No config/CLI/API examples affected |

## Design presentation

### What changes

After auditing all 15 original rows against HEAD on 2026-12-06, 7 rows already fixed on `main` are retired into `## Rows found already fixed` with exact commit SHAs and flipped `plan/journal/` markers. The remaining 8 open defects are repaired here: adding a discriminated `internal/core/bgp/attribute` unit proof for `RFC2545-3-2` and updating `test/encode/new-v6.ci` via `ze-test-judge`, enrolling `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md`, documenting FRR's RFC 8669 Section 3.1 Prefix-SID reset difference in `docs/architecture/testing/interop.md`, making `checkLinkLocalOnlyMultihopWithdraw`'s host-route setup idempotent, verifying QEMU/Linux fixture `plugin/rfc2545-joint-subnet-frr` on Ze's test guest system, diagnosing and fixing FRR's OPENSENT FSM Error (5/0) in `bgp-labeled-withdraw-compatibility-frr`, fixing `test/plugin/rpki-decorator-merge.ci`, and resolving the untracked `rib-rail-two-octet-source.ci` draft.

### Before and after

1. **Retired HEAD-fixed rows:** Before, 7 already-fixed rows (`bgp-sr-policy-gobgp`, `redistribute-family-filter.ci`, `rfc9552.md` five MUST rows, `bgp-gtsm-reject.ci`, `relay-withdraw-nexthop-self.ci`, `bgp-rib` as a relay, `bgp-nexthop-self-local-auto-frr` AIGP) remained open in Child 3 and `plan/journal/`. After, all 7 are retired with HEAD commit evidence and `fixed:` journal markers, leaving only the 8 genuinely open rows.
2. **RFC proof & enrollment (AC-1, AC-2, AC-3):** Before, `RFC2545-3-2` has an unprovable negative tag on `new-v6.ci`, `draft-simpson-idr-flowspec-redirect-02` is absent from `standards/rfc/short/`, and `docs/architecture/testing/interop.md` lacks the scenario prose for FRR's RFC 8669 Section 3.1 Prefix-SID reset. After, `internal/core/bgp/attribute` carries a discriminated `RFC2545-3-2` unit proof, `draft-simpson-idr-flowspec-redirect-02.md` is enrolled and passing `./le rfc check`, and `interop.md` records FRR's reset while Ze stays RFC-compliant.
3. **Remaining fixture, `.ci`, and FRR interop reds (AC-4 to AC-8):** Before, `checkLinkLocalOnlyMultihopWithdraw` uses non-idempotent `ip route add`, `plugin/rfc2545-joint-subnet-frr` failed on an Alpine guest's `frrvty` group, `bgp-labeled-withdraw-compatibility-frr` hit FRR OPENSENT FSM Error 5/0, `rpki-decorator-merge.ci` dropped validation states under load, and an untracked `rib-rail-two-octet-source.ci` draft remained on obsolete syntax. After, each scenario/fixture is verified green on Ze's system with root causes recorded and zero weakened assertions.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Change Ze to reset on Prefix-SID off labeled unicast to match FRR | Violates RFC 8669 Section 3.1 ("It MUST be ignored") and `ai/doors/system.md` RFC-first precedence |
| Add an Alpine-specific `frrvty` workaround to `plugin/rfc2545-joint-subnet-frr` | Violates `ai/META-DECISIONS-SITUATIONAL.md` ("Test systems and labs": test guests run Ze's system, never Alpine) |
| Delete or weaken failing `.ci` tests or RFC tags without replacement proof | Violates `ai/rules/testing.md` and `ai/META-DECISIONS.md` (`ze-test-judge` gate) |

### Documents departed from

none

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** — run `./le rfc check`, `test/plugin/rpki-decorator-merge.ci`, `plugin/rfc2545-joint-subnet-frr` in QEMU, `bgp-linklocal-only-multihop-withdraw-frr`, and `bgp-labeled-withdraw-compatibility-frr` via the main thread to confirm live failure states at HEAD.
2. **Phase: RFC proof, enrollment, and interop docs (AC-1, AC-2, AC-3)** — add the discriminated `internal/core/bgp/attribute` unit test for `RFC2545-3-2`, update `test/encode/new-v6.ci` through `ze-test-judge`, create `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md` and tag its tests, and add the scenario prose for FRR's Prefix-SID reset to `docs/architecture/testing/interop.md`.
3. **Phase: Fixture, `.ci`, and interop repairs (AC-4, AC-5, AC-6, AC-7, AC-8)** — make `checkLinkLocalOnlyMultihopWithdraw` route setup idempotent, verify `plugin/rfc2545-joint-subnet-frr` on Ze's test guest, diagnose and fix `bgp-labeled-withdraw-compatibility-frr` FRR OPENSENT FSM Error 5/0, fix `rpki-decorator-merge.ci`, and resolve the untracked `rib-rail-two-octet-source.ci` draft (routing any newly exposed product bug to Child 1 or Child 2).

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `reference-checked-claim-unchecked` | 2026-10-31 | `new-v6.ci` `RFC2545-3-2` negative tag unprovable; proof owed in an `internal/core/bgp/attribute` unit test |
| `test-against-broken-path` | 2026-10-26 | `bgp-linklocal-only-multihop-withdraw-frr` route setup `File exists` (`check_linklocal_multihop.go`) |
| `test-against-broken-path` | 2026-10-26 | QEMU/Linux FRR oracle fixture `plugin/rfc2545-joint-subnet-frr`: zebra's root not in vty group `frrvty` |
| `implemented-draft-not-enrolled` | 2026-10-21 | `draft-simpson-idr-flowspec-redirect-02` |
| `requirement-applied-outside-the-case-it-names` | 2026-10-20 | `bgp-prefix-sid-malformed-frr` (FRR Prefix-SID reset off labeled unicast) |
| `gate-red-where-nothing-blocks-on-it` | 2026-10-10 | `rpki-decorator-merge.ci` red in an export (`bgp-rs-fastpath.ci` half fixed in `0617289f8b`) |
| `test-against-broken-path` | 2026-10-08 | untracked draft `test/draft/plugin/rib-rail-two-octet-source.ci` |
| `session-never-establishes-with-the-peer` | 2026-10-26 | FRR answers FSM Error (5/0) in OPENSENT, `bgp-labeled-withdraw-compatibility-frr` |

## Rows found already fixed

| Class file | Date | Surface | Evidence |
|------------|------|---------|----------|
| `field-carries-two-meanings` | 2026-10-20 | GoBGP v3.31.0 `pkg/apiutil/attribute.go` (`bgp-sr-policy-gobgp`) | `440ee43f73`, `d26ac7aae7` (`test/interop/Dockerfile.gobgp` upgraded to GoBGP v4.11.0 with upstream `MarshalSRBSID` fix; `gobgp-paths` decodes `ListPath` `EnableOnlyBinary` wire bytes + Extended Communities JSON; all 34 GoBGP scenarios green) |
| `fixture-encodes-an-impossible-state` | 2026-09-06 | `test/parse/redistribute-family-filter.ci` | `3f580cf8f8` replaced `ipv4/vpn` with `ipv4/mpls-vpn` (`le functional parse` 296/296); `10715039f1` and `ce33b20113` migrated to policy chains retaining `ipv4/mpls-vpn` |
| `concurrent-rfc-gate-stale` | 2026-08-25 | `standards/rfc/short/rfc9552.md` five MUST rows (`RFC9552-5.2.1.1-1`, `-5.2.1.1-2`, `-8.2.2-9`, `-8.2.3-5`, `-8.2.6-2`) | `cf4cbb5580`, `04b95f61d5` (`internal/core/bgp/nlri/bgpls/rfc9552_types_descriptor_key_test.go`); `cf4cbb5580`, `20fec75f48` (`internal/component/bgp/reactor/rfc9552_nlri_test.go`); `23a10f500a`, `53384c8751` (`internal/component/bgp/plugins/ls_export/rfc9552_export_test.go`, `export_rfc9552_polarity_test.go`); `97c5303ffd` (`RFC9552-8.2.6-2` `{not-applicable}`) |
| `test-against-broken-path` | 2026-08-10 | `test/plugin/bgp-gtsm-reject.ci` 5.0s timeout | `189821743b` removed hardcoded `:timeout=5s` override on `cmd=foreground:seq=2:exec=ze -:stdin=ze-bgp` |
| `test-against-broken-path` | 2026-08-15 | `test/plugin/relay-withdraw-nexthop-self.ci` | `489d8140f8` gave `dest-peer` distinct `local ip 127.0.0.3` (same-day duplicate of fixed row in `plan/journal/fixture-encodes-an-impossible-state.md`) |
| `test-against-broken-path` | 2026-09-09 | `bgp-rib` as a relay | `test/interop/scenarios/bgp-aggregator-as4-downgrade-bird` moved to `bgp-rs` + `bgp-adj-rib-in` on 2026-09-11; `a27a951239` implemented ordinary `bgp-rib` selected-route dissemination |
| `test-against-broken-path` | 2026-10-06 | `bgp-nexthop-self-local-auto-frr` AIGP | `01ad560278` added `neighbor 172.30.0.2 oad` to `frr.conf`; `690c96d6bf`, `d4373233df`, `fb78206667`, `071a80c5e5`, `88a86751c6` fixed AIGP recovery with lab passing (`7cfadba29b`, `8b0d248393`); `6fd67fe6aa` updated `ze.conf` bus grants |

---

## Implementation Summary

### What Was Implemented
- **AC-1 (`RFC2545-3-2` unit proof & `test/encode/new-v6.ci`):** Added `internal/core/bgp/attribute/rfc2545_mpnlri_test.go` (`TestRFC2545WriteToNextHopLengthOctet`, `TestRFC2545RejectsInvalidIPv6NextHopLengths`) proving `MPReachNLRI.WriteTo` writes length 16 (global) and 32 (global + link-local) at offsets 0 and 7, `CheckedWriteTo`/`ValidateNextHops` refuses unset IPv6 next hops, `AdmitsNextHopOctets` rejects widths outside `{16, 32}`, and `ParseMPReachNLRI` rejects invalid wire lengths with `ErrInvalidNextHopLen`. Removed only the unprovable `RFC2545-3-2 negative` comment from `test/encode/new-v6.ci` (`RFC-approved: encode.new-v6` by independent `ze-test-judge` in `e20b710b06`), recorded discrimination in `standards/rfc/discrimination/rfc2545/RFC2545-3-2.json`, and independently audited `RFC2545-3-{1,2,4}` as `enforced`.
- **AC-2 (`draft-simpson-idr-flowspec-redirect-02` enrollment):** Created `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md`, extraction walk `standards/rfc/extraction/draft-simpson-idr-flowspec-redirect-02.json`, 4 unit tests in `internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go`, RFC tags on `test/plugin/flowspec-redirect-check-refused.ci` and `test/plugin/flowspec-redirect-check-disabled.ci`, 6 discrimination records, and 3 independent audit verdicts (`-3-1` `unimplemented` `{gap}` at `internal/plugins/flowspec-firewall/translate.go::parseExtendedCommunities`; `-3-2` and `-3-3` `enforced`).
- **AC-3 (`bgp-prefix-sid-malformed-frr`):** Recorded FRR 10.3.1 NOTIFICATION 3/5 off-LU Label-Index TLV reset difference in `docs/architecture/testing/interop.md` (scenario prose, Known Vendor Limitations, and `## Facts`) while keeping Ze RFC 8669 Section 3.1 MUST-ignore; added SRv6 SID locator static route `2001:db8:1::/48` to `test/interop/scenarios/bgp-prefix-sid-malformed-frr/ze.conf`; added `jsonHasVPNRoute` in `internal/le/interoplab/bgp/check_engine.go` with `TestJSONHasVPNRoute` in `check_engine_test.go` to parse FRR 10.7.1 RD-keyed VPN JSON and fail closed on empty `{}`.
- **AC-4 (`bgp-linklocal-only-multihop-withdraw-frr`):** Added `ipActionReplace` in `internal/le/interoplab/bgp/names.go` and switched Assertion 1 in `internal/le/interoplab/bgp/check_linklocal_multihop.go::checkLinkLocalOnlyMultihopWithdraw` from `ip route add` to idempotent `ip route replace`; added `internal/le/interoplab/bgp/check_linklocal_multihop_test.go` (`TestCheckLinkLocalOnlyMultihopWithdrawUsesIdempotentRouteReplace`, `TestCheckLinkLocalOnlyMultihopWithdrawRejectsViolations`).
- **AC-5 (`plugin/rfc2545-joint-subnet-frr`):** Added `jointSubnetFRRAccount` / `parseJointSubnetFRRAccount` in `internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_linux.go` (auto-detecting `frr`/`frrvty` and chowning `runtimeDir` when present, falling back to `root:root`), separated `vtysh` stderr from JSON stdout in `jointSubnetFRRCommand`, updated `jointSubnetFRRZeConfig` / `jointSubnetFRRConfig` with RFC 8212 explicit policy + `rs-client true` + local AS `65002` (keeping `65001:7` as ordinary transitive fence), and added `TestParseJointSubnetFRRAccount` in `plugin_fixture_rfc2545_joint_subnet_frr_oracle_linux_test.go`.
- **AC-6 (`bgp-labeled-withdraw-compatibility-frr`):** Traced FRR 10.7.1 OPENSENT NOTIFICATION FSM Error (5/0) to `nexthop_set failed ... intf eth0` caused by `address-family ipv6 vpn` active on an IPv4-only Docker bridge; added dual-stack `ipv6 route 2001:db8:9::9/128 fd00:1e:0::2` to `test/interop/scenarios/bgp-labeled-withdraw-compatibility-frr/frr.conf` (triggering `needsIPv6` in `prepare.go`) and added `/tmp/frr.log` failure attachment in `check_labeled_withdraw.go::checkLabeledWithdrawCompatibility`.
- **AC-7 (`test/plugin/rpki-decorator-merge.ci`):** Added `plugin14RPKISyncedVRPs` and `rpki-ready.gate` synchronization in `internal/test/fixture/plugin_fixture_14.go::plugin14DecoratorMerge` and `option=await-file:path=rpki-ready.gate` in `test/plugin/rpki-decorator-merge.ci` (landed in `eda1c12f5a` with independent `ze-test-judge` `Test-judge:` trailers), and flipped the 2026-10-10 journal row in `plan/journal/gate-red-where-nothing-blocks-on-it.md` to `fixed:` in `e20b710b06` (leaving the 2026-10-12 sibling row untouched).
- **AC-8 (`test/plugin/rib-rail-two-octet-source.ci`):** Registered `plugin/rib-rail-two-octet-source` observer in `internal/test/fixture/plugin_fixture_03.go::init`, rewrote the test in current `bus {}` + `le test peer` syntax with `option=needs-linux`, proved 30/30 parallel stress in QEMU, removed the untracked draft, and promoted `test/plugin/rib-rail-two-octet-source.ci`.
- **Journal rows:** Flipped all 8 owned open rows across 6 `plan/journal/` files to `fixed:` in `e20b710b06`.

### Bugs Found/Fixed
- `bgp-prefix-sid-malformed-frr`: FRR 10.7.1 emits RD-keyed VPN exact-prefix JSON (`{"65001:1":{"prefix":"...","paths":[...]}}`) and `routes.routeDistinguishers` tables rather than default-VRF maps, and `bgp-rib` requires a static cover for SRv6 locator `2001:db8:1::/48` per RFC 9252 §5; fixed in `check_engine.go::jsonHasVPNRoute` + `TestJSONHasVPNRoute` and `ze.conf` (`e20b710b06`).
- `bgp-labeled-withdraw-compatibility-frr`: FRR 10.7.1 closed every session with NOTIFICATION 5/0 in OPENSENT because `address-family ipv6 vpn` lacked an IPv6 address on `eth0` (`needsIPv6` provisioned IPv4-only); fixed by adding `ipv6 route 2001:db8:9::9/128 fd00:1e:0::2` in `frr.conf` (`e20b710b06`).
- `plugin/rfc2545-joint-subnet-frr`: `vtysh` stderr warnings were merged into JSON stdout, and `rs-client true` on local AS `65001` treated control community `65001:7` as an RFC 7947 Euro-IX control community; fixed in `plugin_fixture_rfc2545_joint_subnet_frr_oracle_linux.go` (`e20b710b06`).

### Documentation Updates
- `docs/architecture/testing/interop.md`: updated `## Facts` rows for `bgp-labeled-withdraw-compatibility-frr` and `plugin/rfc2545-joint-subnet-frr`, added `bgp-prefix-sid-malformed-frr` scenario prose and the FRR row in Known Vendor Limitations (`e20b710b06`).
- `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md`: created full enrolled RFC summary (`e20b710b06`). `docs/features/rfc-status.md` is derived on demand and not tracked in git (`8ae7424594`).
- `bin/le-child1-ci/le doc check all`: 0 issues on any Child 3 file; `bin/le-child1-ci/le spec citation anchors spec plan/release/fixes/spec-bgp-one-off-defects-3-tests-and-interop.md`: exit 0.

### Deviations from Plan
- Placed AC-1 unit tests in dedicated `internal/core/bgp/attribute/rfc2545_mpnlri_test.go` instead of appending to `mpnlri_test.go`, and AC-2 unit tests in dedicated `internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go` for clean RFC-named separation.
- AC-7's `test/plugin/rpki-decorator-merge.ci` and `internal/test/fixture/plugin_fixture_14.go` edits landed in `eda1c12f5a` alongside other judged plugin `.ci` updates; `e20b710b06` landed all remaining Child 3 files and flipped the 2026-10-10 journal row to `fixed:`.
- `standards/rfc/short/rfc2545.md` needed no edit because `RFC2545-3-2` row wording was already exact; only `standards/rfc/discrimination/rfc2545/RFC2545-3-2.json` and `standards/rfc/audit/rfc2545/RFC2545-3-{1,2,4}.json` were updated.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Retire 7 already-fixed rows with HEAD evidence | Done | `## Rows found already fixed`, `65f61e8d75` | All 7 pre-impl retired rows flipped `fixed:` |
| Repair all 8 open BGP test, fixture, interop, and RFC-enrollment rows | Done | `e20b710b06`, `eda1c12f5a` | All 8 ACs implemented and verified; all 8 journal rows flipped `fixed:` |
| Every test/RFC-tag change judged by independent `ze-test-judge` | Done | `RFC-approved: encode.new-v6` (`e20b710b06`); `Test-judge:` trailers (`eda1c12f5a`) | `bin/le-child1-ci/le test weakened check base origin/main`: 0 findings on Child 3 files |
| No product defects masked in fixtures | Done | Verified across all 8 ACs | Every failure traced to test/fixture/interop/RFC-enrollment root cause |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `internal/core/bgp/attribute/rfc2545_mpnlri_test.go::TestRFC2545WriteToNextHopLengthOctet`, `TestRFC2545RejectsInvalidIPv6NextHopLengths`; `internal/core/bgp/attribute/mpnlri.go::MPReachNLRI.WriteTo`, `ValidateNextHops`, `CheckedWriteTo`, `ParseMPReachNLRI`; `test/encode/new-v6.ci`; `standards/rfc/discrimination/rfc2545/RFC2545-3-2.json`; `standards/rfc/audit/rfc2545/RFC2545-3-{1,2,4}.json` | `-race` PASS (1.275s), `new-v6.ci` PASS (3.0s), `RFC-approved:` trailer, audited `enforced` |
| AC-2 | Done | `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md`; `standards/rfc/extraction/draft-simpson-idr-flowspec-redirect-02.json`; `internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go::TestDraftSimpsonFlowSpecRedirect*`; `internal/component/bgp/plugins/rib/rib_flowspec_redirect.go::flowSpecRedirectRefused`, `parseFlowSpecRedirectConfig`, `flowSpecRedirectLevel`, `stripFlowSpecRedirect`; `test/plugin/flowspec-redirect-check-{refused,disabled}.ci` | `-race` PASS (1.788s), both `.ci` PASS (1.6s each), 6 discrimination records, audited (`-3-1` `unimplemented`, `-3-2`/`-3-3` `enforced`), `./le rfc check` 0 violations |
| AC-3 | Done | `docs/architecture/testing/interop.md` (`## Facts`, scenario prose, Known Vendor Limitations); `internal/le/interoplab/bgp/check_engine.go::jsonHasVPNRoute`, `waitFRRRoute`; `internal/le/interoplab/bgp/check_engine_test.go::TestJSONHasVPNRoute`; `test/interop/scenarios/bgp-prefix-sid-malformed-frr/ze.conf` | `TestJSONHasVPNRoute` `-race` PASS (2.926s); QEMU FRR 10.7.1 `bgp-prefix-sid-malformed-frr` PASS (1m17s) |
| AC-4 | Done | `internal/le/interoplab/bgp/names.go::ipActionReplace`; `internal/le/interoplab/bgp/check_linklocal_multihop.go::checkLinkLocalOnlyMultihopWithdraw`; `internal/le/interoplab/bgp/check_linklocal_multihop_test.go::TestCheckLinkLocalOnlyMultihopWithdrawUsesIdempotentRouteReplace`, `TestCheckLinkLocalOnlyMultihopWithdrawRejectsViolations` | `-race` PASS (2.926s); QEMU FRR 10.7.1 `bgp-linklocal-only-multihop-withdraw-frr` PASS (2m33s) |
| AC-5 | Done | `internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_linux.go::jointSubnetFRRAccount`, `parseJointSubnetFRRAccount`, `runJointSubnetFRR`; `internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_oracle_linux.go::jointSubnetFRRZeConfig`, `jointSubnetFRRConfig`, `jointSubnetFRRCommand`; `plugin_fixture_rfc2545_joint_subnet_frr_oracle_linux_test.go::TestParseJointSubnetFRRAccount` | QEMU Ze `7.3.0-ze` + FRR 10.7.1 `same-link` PASS & `split-link` PASS; Linux unit tests PASS |
| AC-6 | Done | `test/interop/scenarios/bgp-labeled-withdraw-compatibility-frr/frr.conf`; `internal/le/interoplab/bgp/prepare.go::needsIPv6`; `internal/le/interoplab/bgp/check_labeled_withdraw.go::checkLabeledWithdrawCompatibility`; `docs/architecture/testing/interop.md` (`## Facts`) | QEMU FRR 10.7.1 `bgp-labeled-withdraw-compatibility-frr` PASS (3m1s) |
| AC-7 | Done | `internal/test/fixture/plugin_fixture_14.go::plugin14RPKISyncedVRPs`, `plugin14DecoratorMerge`; `test/plugin/rpki-decorator-merge.ci`; `plan/journal/gate-red-where-nothing-blocks-on-it.md` (2026-10-10 row) | `eda1c12f5a` (`Test-judge:` trailers), 80/80 stress-repro PASS + live PASS (1.7s); 2026-10-12 sibling row untouched |
| AC-8 | Done | `internal/test/fixture/plugin_fixture_03.go::init` (`plugin/rib-rail-two-octet-source`); `internal/test/fixture/plugin_fixture_03_route_server.go::routeServerObserver03`; `test/plugin/rib-rail-two-octet-source.ci` | 30/30 parallel QEMU stress PASS; promoted live PASS (3.2s); draft removed |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `MPReachNLRI.WriteTo` next-hop length octet (`RFC2545-3-2`) | Done | `internal/core/bgp/attribute/rfc2545_mpnlri_test.go` | `go test -race` PASS (1.275s) + discrimination recorded |
| `draft-simpson-idr-flowspec-redirect-02` unit + `.ci` + RFC gate | Done | `internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go`, `test/plugin/flowspec-redirect-check-{refused,disabled}.ci`, `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md` | `go test -race` PASS (1.788s), `.ci` PASS (1.6s each), `./le rfc check` 0 violations |
| `new-v6.ci` | Done | `test/encode/new-v6.ci` | Live PASS (3.0s) after independent `ze-test-judge` approval |
| `rpki-decorator-merge.ci` | Done | `test/plugin/rpki-decorator-merge.ci` | 80/80 stress PASS + live PASS (1.7s) |
| `rib-rail-two-octet-source.ci` | Done | `test/plugin/rib-rail-two-octet-source.ci` | 30/30 parallel QEMU stress PASS + live PASS (3.2s) |
| `plugin/rfc2545-joint-subnet-frr` | Done | `internal/test/fixture/plugin_fixture_rfc2545_joint_subnet_frr_linux.go` | QEMU Ze `7.3.0-ze` + FRR 10.7.1 `same-link` & `split-link` PASS |
| `bgp-prefix-sid-malformed-frr` | Done | `test/interop/scenarios/bgp-prefix-sid-malformed-frr/` | QEMU FRR 10.7.1 PASS (1m17s) + `TestJSONHasVPNRoute` PASS |
| `bgp-linklocal-only-multihop-withdraw-frr` | Done | `test/interop/scenarios/bgp-linklocal-only-multihop-withdraw-frr/` | QEMU FRR 10.7.1 PASS (2m33s) + `check_linklocal_multihop_test.go` PASS |
| `bgp-labeled-withdraw-compatibility-frr` | Done | `test/interop/scenarios/bgp-labeled-withdraw-compatibility-frr/` | QEMU FRR 10.7.1 PASS (3m1s) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 8 ACs' Go tests, interop checkers, Go fixtures, `.ci` files, scenario configs, RFC artifacts, `interop.md`, and 6 journal files | Done | Landed in `eda1c12f5a` (AC-7 fixture + `.ci`) and `e20b710b06` (all remaining 37 files); `rfc2545_mpnlri_test.go` and `draft_simpson_idr_flowspec_redirect_02_test.go` created as dedicated RFC-named test files |

### Audit Summary
- **Total items:** 8 active ACs + 7 pre-impl retired rows (15 original journal rows)
- **Done:** 8/8 active ACs + 7/7 retired rows (all 15 rows `fixed:`)
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 3 minor file-layout deviations (recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Direct discriminated `RFC2545-3-2` unit proof and clean `new-v6.ci` tag (AC-1) | `-race` unit + functional + RFC discrimination/audit | `internal/core/bgp/attribute/rfc2545_mpnlri_test.go` PASS (1.275s); `test/encode/new-v6.ci` PASS (3.0s, `RFC-approved:`); `standards/rfc/discrimination/rfc2545/RFC2545-3-2.json` & `audit/rfc2545/RFC2545-3-{1,2,4}.json` (`enforced`); `./le rfc check` 0 violations |
| Enroll `draft-simpson-idr-flowspec-redirect-02` with discriminated proofs and honest `{gap}` (AC-2) | `-race` unit + functional + RFC discrimination/audit | `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md`, `extraction/`, 6 discrimination records, 3 audit verdicts (`-3-1` `unimplemented`, `-3-2`/`-3-3` `enforced`); `draft_simpson_idr_flowspec_redirect_02_test.go` PASS (1.788s); `flowspec-redirect-check-{refused,disabled}.ci` PASS (1.6s each); `./le rfc check` 0 violations |
| FRR interop proofs green without weakening RFC compliance (AC-3, AC-4, AC-6) | Docker FRR 10.7.1 interop + `-race` unit | QEMU docker-lab FRR 10.7.1: `bgp-prefix-sid-malformed-frr` PASS (1m17s), `bgp-linklocal-only-multihop-withdraw-frr` PASS (2m33s), `bgp-labeled-withdraw-compatibility-frr` PASS (3m1s); `TestJSONHasVPNRoute` & `TestCheckLinkLocalOnlyMultihopWithdraw*` PASS (2.926s); `docs/architecture/testing/interop.md` updated |
| QEMU/Linux FRR oracle and BGP `.ci` fixtures reliable on Ze's system (AC-5, AC-7, AC-8) | QEMU/Linux fixture + functional stress tests | `plugin/rfc2545-joint-subnet-frr` `same-link` PASS & `split-link` PASS on Ze `7.3.0-ze` + FRR 10.7.1 (`TestParseJointSubnetFRRAccount` PASS); `rpki-decorator-merge.ci` 80/80 stress PASS + live PASS (1.7s, `Test-judge:` approved); `test/plugin/rib-rail-two-octet-source.ci` 30/30 parallel QEMU stress PASS + live PASS (3.2s) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Sibling 2026-10-12 `rpki-decorator-merge.ci` load-independence stress flake (`plan/journal/gate-red-where-nothing-blocks-on-it.md`) | Explicitly out of Child 3 scope (owned by the load-independence spec; Child 3 owns only the 2026-10-10 row) | `plan/post-release/engineering/spec-test-verdicts-independent-of-load.md` |
| Umbrella retirement closure after all three children close | Children 1 (`spec-bgp-one-off-defects-1-bgp-engine`) and 2 (`spec-bgp-one-off-defects-2-bgp-plugins`) are closed; Child 3 closes next, then the umbrella closes | `plan/release/fixes/spec-bgp-one-off-defects.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bgp-one-off-defects-3-tests-and-interop-a94054b2-4ae5-4d65-85c8-e2ca796720c0.md` |
| `./le spec review check` | clean (20 files pinned, verdict=clean) |
| Rounds | 1 (independent `/ze-close` + `/ze-review` + `/ze-review-spec` + style + security + docs + design-documents verdict: CLEAN — 0 BLOCKER, 0 ISSUE, 2 NOTE) |
| Reviewer lenses used | logic + wiring + style (`docs/contributing/ze-go-style.md` 7 questions + `go style check`), security + allocation + RFC/interop, docs + design-documents + spec completeness |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| - | none | 0 BLOCKER, 0 ISSUE (2 NOTE: `"ipv6 vpn"` literal in `check_engine.go::waitFRRRoute`; pre-impl `interop.md` Facts quotes in `## Design documents` preserved for `DesignDigest` stability) | - | n/a |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/core/bgp/attribute/rfc2545_mpnlri_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 8026 6 Dec 09:41` |
| `internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 11877 6 Dec 09:41` |
| `internal/le/interoplab/bgp/check_linklocal_multihop_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 6088 6 Dec 11:59` |
| `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md` | Yes | `-rw-r--r--@ 1 thomas staff 11631 6 Dec 09:40` |
| `standards/rfc/extraction/draft-simpson-idr-flowspec-redirect-02.json` | Yes | `-rw-r--r--@ 1 thomas staff 3365 6 Dec 09:55` |
| `standards/rfc/discrimination/rfc2545/RFC2545-3-2.json` | Yes | `-rw-r--r--@ 1 thomas staff 15264 6 Dec 10:01` |
| `standards/rfc/discrimination/draft-simpson-idr-flowspec-redirect-02/DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-{2,3}.json` | Yes | `1928` and `1983` bytes (`6 Dec 10:11`, `10:23`) |
| `test/encode/new-v6.ci`, `test/plugin/flowspec-redirect-check-{refused,disabled}.ci`, `test/plugin/rpki-decorator-merge.ci`, `test/plugin/rib-rail-two-octet-source.ci` | Yes | `3655`, `5181`, `4657`, `2530`, `4578` bytes (`test/draft/plugin/rib-rail-two-octet-source.ci`: absent) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Discriminated `RFC2545-3-2` unit proof + judged `new-v6.ci` tag removal | Source read: `rfc2545_mpnlri_test.go` + `mpnlri.go::MPReachNLRI.WriteTo`/`ValidateNextHops` + `new-v6.ci`; `e20b710b06` `-race` PASS (1.275s), `new-v6.ci` PASS (3.0s), `RFC-approved:` trailer, `test weakened check` 0 Child 3 findings |
| AC-2 | Enrolled `draft-simpson-idr-flowspec-redirect-02.md` + tagged unit/`.ci` tests + `./le rfc check` | Source read: `draft-simpson-idr-flowspec-redirect-02.txt` vs `short/` verbatim MUSTs, `rib_flowspec_redirect.go`, `draft_simpson_idr_flowspec_redirect_02_test.go`, `flowspec-redirect-check-{refused,disabled}.ci`; `-race` PASS (1.788s), `.ci` PASS (1.6s), `./le rfc check` 0 violations |
| AC-3 | FRR Prefix-SID peer difference recorded + `bgp-prefix-sid-malformed-frr` green | Source read: `docs/architecture/testing/interop.md` (`## Facts`, scenario prose, Known Vendor Limitations), `check_engine.go::jsonHasVPNRoute`, `ze.conf`; `TestJSONHasVPNRoute` PASS (2.926s), QEMU FRR 10.7.1 PASS (1m17s) |
| AC-4 | Idempotent `ip route replace` in `checkLinkLocalOnlyMultihopWithdraw` + green interop | Source read: `names.go::ipActionReplace`, `check_linklocal_multihop.go::checkLinkLocalOnlyMultihopWithdraw`, `check_linklocal_multihop_test.go`; `-race` PASS (2.926s), QEMU FRR 10.7.1 PASS (2m33s) |
| AC-5 | `plugin/rfc2545-joint-subnet-frr` passes both cases on Ze `7.3.0-ze` guest | Source read: `plugin_fixture_rfc2545_joint_subnet_frr_linux.go::jointSubnetFRRAccount`, `_oracle_linux.go::jointSubnetFRRCommand`/`jointSubnetFRRZeConfig`, `TestParseJointSubnetFRRAccount`; QEMU Ze `7.3.0-ze` + FRR 10.7.1 `same-link` & `split-link` PASS |
| AC-6 | Traced FRR OPENSENT FSM Error 5/0 + `bgp-labeled-withdraw-compatibility-frr` green | Source read: `frr.conf` (`ipv6 route 2001:db8:9::9/128 fd00:1e:0::2`), `prepare.go::needsIPv6`, `check_labeled_withdraw.go::checkLabeledWithdrawCompatibility`, `interop.md` (`## Facts`); QEMU FRR 10.7.1 PASS (3m1s) |
| AC-7 | `rpki-decorator-merge.ci` VRP-sync gate + 2026-10-10 journal row fixed | Source read: `plugin_fixture_14.go::plugin14RPKISyncedVRPs`/`plugin14DecoratorMerge`, `rpki-decorator-merge.ci` (`option=await-file:path=rpki-ready.gate`); `eda1c12f5a` (`Test-judge:` trailers), 80/80 stress + live PASS (1.7s); 2026-10-10 row `fixed:` in `e20b710b06` |
| AC-8 | Promoted current-syntax `test/plugin/rib-rail-two-octet-source.ci` + observer | Source read: `plugin_fixture_03.go::init` (`routeServerObserver03(2, true)`), `test/plugin/rib-rail-two-octet-source.ci` (exact hex verified byte-by-byte, `option=needs-linux`); 30/30 parallel QEMU stress PASS + live PASS (3.2s) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| IPv6 global-only MP_REACH encode through `ze` | `test/encode/new-v6.ci` | Yes (read in full; exact `800E26 0002 01 10 2a02:b80:0:2::1` wire & JSON assertions intact; live PASS 3.0s) |
| FlowSpec redirect EBGP default refusal & per-session disable through `ze` + `bgp-rib` + `bgp-rs` | `test/plugin/flowspec-redirect-check-refused.ci`, `test/plugin/flowspec-redirect-check-disabled.ci` | Yes (read both files in full; exact wire hex assertions for stripped `0x0800`/len 0 vs preserved `0x0800`/next-hop `192.0.2.77`; live PASS 1.6s each) |
| RPKI decorator merge after VRP sync through `ze` + `bgp-rpki` + `bgp-rpki-decorator` | `test/plugin/rpki-decorator-merge.ci` | Yes (read in full + `plugin_fixture_14.go`; awaits `rpki-ready.gate`, verifies `valid`, `invalid`, `not-found` + `update.attr`; 80/80 stress + live PASS 1.7s) |
| Ordinary `bgp-rib` 2-octet-to-4-octet AS_PATH reconciliation through `ze` + `bgp-rib` | `test/plugin/rib-rail-two-octet-source.ci` | Yes (read in full + `plugin_fixture_03.go::init`; exact 55-octet reconciled UPDATE hex with `[65000, 65001, 4200000123]` and no `AS4_PATH`; 30/30 stress + live PASS 3.2s) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | All 8 remaining journal rows traced and fixed in tests, fixtures, interop checkers/configs, `interop.md`, and `standards/rfc/` (`eda1c12f5a`, `e20b710b06`) with zero masked product bugs |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Interop peer differences & verified lab facts (`docs/architecture/testing/interop.md`) | `## Facts`, scenario prose, and Known Vendor Limitations match `inject.msg`, `frr.conf`, `check_engine.go`, `plugin_fixture_rfc2545_joint_subnet_frr*.go`; `bin/le-child1-ci/le doc check all`: 0 findings on Child 3 edits | Yes |
| Enrolled FlowSpec redirect draft (`standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md`) | Verbatim Section 3 MUSTs checked against `standards/rfc/drafts/draft-simpson-idr-flowspec-redirect-02.txt`; `docs/features/rfc-status.md` is derived on demand (`8ae7424594`, untracked) | Yes |
| Non-applicable doc categories (config, CLI, API, plugins, wire format, metrics, comparison) | `git show --stat e20b710b06` touches 0 production runtime/YANG/CLI/API files; `bin/le-child1-ci/le spec citation anchors spec plan/release/fixes/spec-bgp-one-off-defects-3-tests-and-interop.md` exited 0 | Yes |
| Tracked spec citers (`git grep -n "spec-bgp-one-off-defects-3-tests-and-interop"`) | All 5 path citations in `plan/release/fixes/spec-bgp-one-off-defects.md` restated as bare stem `spec-bgp-one-off-defects-3-tests-and-interop` (`closed`) | Yes |
