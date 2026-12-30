// Design: docs/architecture/testing/interop.md -- registration of the helper scenarios, and of the observer of the hard clear.
// Related: check_gr_helper_timers.go -- the checkers this file registers.
// Related: check_gr_notification_frr.go -- the phase that needs the third speaker.
// Related: prepare_gr_helper_timers.go -- the second start of the neighbor, and the third speaker.
// Related: speaker_gr_helper.go -- the second source.
package bgp

func init() {
	specialCheckers[scenarioGRHelperTimersFRR] = checkGRHelperTimersFRR
	specialCheckers[scenarioGRHelperTimersBIRD] = checkGRHelperTimersBIRD
	registerPeerPreparation(scenarioGRHelperTimersFRR, prepareGRHelperTimersFRR)
	registerPeerPreparation(scenarioGRHelperTimersBIRD, prepareGRHelperTimersBIRD)
	registerPeerPreparation(scenarioGracefulRestartFRR, addThirdSpeaker)
	speakerRunners[grHelperSourceOracle] = runGRHelperSource
}
