// Design: docs/architecture/testing/interop.md -- preserve GR baseline, add LLGR lifecycle.
package bgp

func init() {
	specialCheckers[scenarioGracefulRestartFRR] = checkLLGRIndependentFRR
	specialCheckers["bgp-llgr-per-family-frr"] = checkLLGRPerFamilyFRR
	specialCheckers[llgrStaleReceivedScenario] = checkLLGRStaleReceivedFRR
	// The same frr-backup.conf role, at the same address, as the transit scenario.
	registerPeerPreparation(llgrStaleReceivedScenario, prepareBestRouteTransitFRR)
	speakerRunners[llgrSourceOracle] = runLLGRSource
}
