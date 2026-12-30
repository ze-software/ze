// Design: docs/architecture/testing/interop.md -- registration of the scenarios on what Ze does after its own restart.
// Related: check_gr_restart_state.go -- the checkers of the Restart State bit.
// Related: check_gr_default_deferral.go -- the checker of the default deferral.
// Related: prepare_gr_restart_state.go -- their preparations.
package bgp

func init() {
	specialCheckers[scenarioGRStatePlannedFRR] = checkGRStatePlannedFRR
	specialCheckers[scenarioGRStatePlannedBIRD] = checkGRStatePlannedBIRD
	specialCheckers[scenarioGRStateCrashFRR] = checkGRStateCrashFRR
	specialCheckers[scenarioGRStateCrashBIRD] = checkGRStateCrashBIRD
	specialCheckers[scenarioGRDefaultDeferral] = checkGRDefaultDeferral
	registerPeerPreparation(scenarioGRStatePlannedFRR, prepareGRMarkerOrder(frrHostNumber))
	registerPeerPreparation(scenarioGRStatePlannedBIRD, prepareGRStatePlannedBIRD)
	registerPeerPreparation(scenarioGRStateCrashFRR, prepareGRMarkerOrder(frrHostNumber))
	registerPeerPreparation(scenarioGRStateCrashBIRD, prepareGRMarkerOrder(grRetentionBIRDHost))
	registerPeerPreparation(scenarioGRDefaultDeferral, prepareGRDefaultDeferral)
}
