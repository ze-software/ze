// Design: docs/architecture/testing/interop.md -- registration of the scenarios on the Forwarding State bit of a restarted Ze.
// Related: check_gr_restart_bits.go -- the checkers this file registers.
// Related: prepare_gr_restart_bits.go -- their preparation.
package bgp

func init() {
	specialCheckers[scenarioGRRestartBitsFRR] = checkGRRestartBitsFRR
	specialCheckers[scenarioGRRestartBitsBIRD] = checkGRRestartBitsBIRD
	registerPeerPreparation(scenarioGRRestartBitsFRR, prepareGRRestartBits(frrHostNumber))
	registerPeerPreparation(scenarioGRRestartBitsBIRD, prepareGRRestartBits(grRetentionBIRDHost))
}
