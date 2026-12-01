# Handover: spec-doctor-coverage-6-bgp-engine, after phase 3 (2026-11-30, Linux server)

**Update, 2026-12-01.** Phases 1 to 3 are committed and their evidence is consolidated in `plan/release/validation/spec-doctor-coverage-6-bgp-engine.md` under “Implementation progress”. Phase 1 is `064c99f944`, the initial phase 2/3 work is in `33552c0deb`, the tested fixes are in `cc4e16aa4e`, and the spec update is `f9b21400fa`. Thomas decided that Ze reports a broken peer while the engine stays available. An accepted correction retries every neighbour whose effective transport, negotiation or encoding requires a new session. The SSH test established the corrected neighbour and received End-of-RIB.

To resume, claim the spec and read its current phase, acceptance criteria and “Choices for Thomas”. The remaining implementation work begins at P4 and P5. The 2026-11-30 notes below describe the earlier checkpoint. The commit tool retains this dated handover while the doctor-coverage series is open.

---

Spec: plan/release/validation/spec-doctor-coverage-6-bgp-engine.md (approved by Thomas, Status in-progress, claimed by session 7922087b, which ended when the token plan ran out). Claim it again with ./le spec claim spec-doctor-coverage-6-bgp-engine.md. Detailed phase handoffs (files, owed commands, do-not-assume): tmp/session/2026-11-30-131403/state/session-state-doctor-coverage-6-bgp-engine-7922087b-8d51-48b6-adc6-a12fae324cfd.md, section "RESUME HERE" and the P1, P2, P3 handoffs above it. This handover holds what a new session needs if that file is gone. It moves into the spec, and this file is removed, once a session has done the spec-edit reading (the spec-edit hook wants about 45 source files and every design section read first).

## Done

| Item | State |
|------|-------|
| P1 codes and bus (AC-1 to AC-4, AC-7 to AC-11, AC-13 to AC-15, AC-17) | Committed 064c99f944. Tested; test changes approved by ze-test-judge. Wiring test test/plugin/doctor-bgp-session-stuck.ci discriminated: blanking the stuck raise's fix turns it red. Removing the event-code registration does NOT turn it red (recent-events shows an active warning whatever its registration); TestBGPReportCodesAreDoctorCodes pins the registration |

## In the working tree, uncommitted

| Item | State |
|------|-------|
| P2 runtime snapshot (AC-5, AC-12, AC-16): reactor/doctor_snapshot.go, register_doctor_runtime.go, doctor_runtime_test.go, bgp/server/register_doctor_codes.go and validate.go, reactor.go, peer.go, recent_cache.go, docs (doctor-and-health-checks.md "The BGP engine's runtime check", api/process-protocol.md) | Written; its targeted reactor tests are green |
| P3 local checks (AC-18, AC-20 to AC-25): bgp/config/config_findings_doctor.go and _test.go, doctor_checks.go, resolve.go, bus_requirements.go, policy_absence_doctor_test.go; reactor/doctor_config_findings.go and _test.go, register_config_findings.go, config.go, reactor_dynamic.go, peer_forward_facts.go; drafts test/draft/ui/doctor-bgp-rfc8212.ci and test/draft/ui/doctor-bgp-peer-incomplete.ci; docs | Written; reactor targeted tests green; bgp/config RED in TestDoctorBGPRouteServerAttach and TestDoctorBGPRFC8212 (log tmp/session/2026-11-30-131403/scratch/job-unit-pkg-92f4de33.log), not yet diagnosed |
| P2 continuation (C12) | STOPPED mid-work. It may have left a partial edit around validatePeerFamilies, refusePeerStart and peerStartRefusal in internal/component/bgp/reactor. Read git diff there first |

## Next steps, in order

1. Diagnose and fix the two bgp/config reds. Check the stopped C12 edit.
2. Finish P2 (fable tier, it is creative):
   - C12 reachability: at boot no config reaches the refusal (family names parse only when a compiled plugin registered them). One unproven reload route: an external plugin declaring a family in encode mode, a reload adding it to a peer, a later reload that auto-loads a plugin, which reruns StartPeers. It is closed if the reload commit runs the YANG validator "registered-address-family" with a registry. If open, write test/draft/plugin/doctor-bgp-peers-not-started.ci through it; if closed, the check guards an internal defect and AC-16's wiring row needs another proof. That changes the spec's proof, so present it to Thomas.
   - Defect to fix: a StartPeers rerun after the peers started records peerStartRefusal, so bgp-runtime would say running peers were not started.
   - Moved into bgp-runtime: AC-21's runtime half (read DynamicGroupConfig.Refusals), AC-24's runtime row, and R-6 (bgp-runtime declares doctor-bgp-prefix-stale and omits a subject the config half reports, so a stale prefix shows once).
3. Run the P2 and P3 owed commands (listed in their handoffs): the package tests, the AC-61 discrimination breaks, the two ui drafts (draft run, stress run, promote to test/ui/), test bgp reload --pattern tx-bgp-rollback, lint, ./le arch doctor-coverage check, ./le doc check all. Use ./le --name session for functional tests (the shared le is stale), and the existing bin/le-s-<session>/le when another session's half-written code stops le from building.
4. Commit P2 and P3. Other sessions have uncommitted work in reactor/session.go, reactor/session_write.go (export-input replay), bgp/plugin/register.go (filter definition events), docs/architecture/core-design.md and doctor-and-health-checks.md: commit only this spec's hunks there (./le commit create ... hunks <path> <patch>), as 064c99f944 did.
5. Spec bookkeeping (needs the spec-edit reading): a verdict row for docs/architecture/core-design.md, Design decisions, row of 2026-11-29 ("The two rows of 2026-11-26 above hold for the additional services only"), the decision-row count 61 to 62, Risks rows R-7 to R-9 (P2) and A-7 confirmed, A-8 (P3), Phase 3/6. Then re-run ze-design-judge: it refused at digest 33390751b902 only for that missing row; the three rows P1 added hold.
6. P4 watches and listeners, P5 refusal record, P6 remaining lines (the spec's Implementation Steps table), then /ze-close.

## Waiting on Thomas

| Question | Reading in force |
|----------|------------------|
| When a peer's config is broken (incomplete peer, family no plugin decodes, dynamic group with no router-id), does spec 6 only report it, or also keep ze out of service, as the 2026-11-29 essential-services row would require? | Only report it: spec 6 changes no boot behaviour. Under it, step 5's verdict row is "agrees" and AC-20 and AC-21 stop citing the 2026-11-26 row as the reason |
| A refused peer start is cleared only by a restart; should a commit clear it? | Unchanged: the finding names ze request restart |

## Known reds not caused by this spec

reactor TestRefreshForwardedRouteKeepsRailOrder and TestOriginRuntimeEndedProducerKeepsOnlyOriginalWire (another session's replay work); doctor TestRunChecksExecutesRegisteredPluginCheck; fixture TestToolFixturesReachTheirProducer, TestRulesFixtureRootAliasesReachOnlyOwnedTree, TestPluginObserversWaitForTheScriptedPeer; terminaldemo PTY READY timeouts and TestShowcaseBaseTreeAcceptsActualBaseline.
