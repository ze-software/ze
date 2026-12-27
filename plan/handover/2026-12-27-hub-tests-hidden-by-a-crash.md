# Handover: hub tests that a crash had hidden (2026-12-27)

**Spec:** none owns this
**Goal:** settle 17 failing tests of `cmd/ze/hub` before the release

A crash in the setup of `TestCommitKeepsSessionListener/gnmi_session_listener_lockout`
(added in `f98f754d33`) ended the test binary, so no test after it ran. Commit
`6d6de3a25c` removes the crash. The package then runs to its end and these fail.
None was caused by the fleet work that found them.

| Test | What it answers | Known |
|------|-----------------|-------|
| `TestPlanLGEndpointsLeavesUnservableEntriesDown` | The endpoint holds an instance and an address, and the test expects neither | Expectation from before the network-instance change |
| `TestServicesNotStartedCheckIsRegisteredWithItsCode` | The check also has the code `doctor-listen-variable-ignored` | Expectation from before the code was added |
| `TestCorrectedListenerEntryClearsItsReport` | The fix no longer says "then restart ze" | Cause not looked for |
| `TestEveryMigratedServiceMovesTheListenersOfItsBlock` (gnmi, prometheus) | No listener is moved | Cause not looked for |
| `TestStartReportsDefaultListenerConflict` (ssh with mcp, web with looking glass) | The message differs. It holds "(, from an empty server list)" | Cause not looked for. The stray comma reaches an operator |
| `TestRunReloadWithoutAPIBlockPreservesAcceptedAPIToken` | The listener set is not empty | Cause not looked for |
| `TestRunReloadDefersHostMutationsUntilAfterPromotion` | An accepted reload does not write `resolv.conf` | Cause not looked for |
| `TestReloadCompleteMarkerDoesNotCollide` | Another log line holds the reload marker | Cause not looked for |
| `TestLGCertificateEnvWins`, `TestLGCertificateEnvWinsOnReloadWithNoServerEntry` | The looking glass takes the certificate of the file, not of the environment | Cause not looked for |
| `TestReloadPlaintextLGKeepsCertificateInert` | A looking glass with no TLS entry names a certificate | Cause not looked for |
| `TestRollbackReloadRestoresInstalledListenerCertificate` | No error where one is expected | Cause not looked for |
| `TestMCPAuthReloadEnvStartedIgnoresEnabledLeaf`, `TestMCPAuthReloadPreservesFixedSettings` | The reload is refused | Cause not looked for |
| `TestGNMIReadableCertStarted` | gNMI does not start over readable TLS material | Cause not looked for |
| `TestBuiltinPeerGuardStartupDiagnostic/wire_collision` | Two builtins register `ze-plugin:system-plugin-restart` | Cause not looked for |
| `TestStreamingOneShotAnswersCarryData` | The interface plugin finds no backend on the Mac | Cause not looked for |

`TestBuildTag_Container_PresentBinaryLinksNoUnusedRuntime` failed before the crash
was removed too.

## Next

Run `./le test unit pkg path cmd/ze/hub/` (about four minutes). For each test read the
producer first: some of these may be defects of Ze, not old expectations. A changed
expectation needs `ze-test-judge`. Remove this file when all are settled.
