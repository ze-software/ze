// Design: docs/architecture/testing/interop.md -- BIRD 3 Graceful Restart retention scenario registration.
// Related: prepare_gr_retention_bird.go -- peer preparation mounting bird-after.conf and recovery wrapper.
// Related: check_gr_retention_bird.go -- the checker this file registers.
// Related: test/interop/scenarios/bgp-gr-retention-bird -- declarative Ze and BIRD inputs.
package bgp

func init() {
	specialCheckers[scenarioGRRetentionBIRD] = checkGRRetentionBIRD
	registerPeerPreparation(scenarioGRRetentionBIRD, prepareGRRetentionBIRD)
}
