// Design: docs/architecture/testing/interop.md -- registration of the restart marker scenarios.
// Related: check_gr_marker_order.go -- the checkers this file registers.
// Related: prepare_gr_marker_order.go -- the supervisor of Ze and its first capture.
// Related: speaker_gr_marker.go -- the source of the routes and the sink behind the helper.
package bgp

func init() {
	specialCheckers[scenarioGRMarkerOrderFRR] = checkGRMarkerOrderFRR
	specialCheckers[scenarioGRMarkerOrderBIRD] = checkGRMarkerOrderBIRD
	registerPeerPreparation(scenarioGRMarkerOrderFRR, prepareGRMarkerOrder(frrHostNumber))
	registerPeerPreparation(scenarioGRMarkerOrderBIRD, prepareGRMarkerOrder(grRetentionBIRDHost))
	speakerRunners[grMarkerSourceOracle] = runGRMarkerSource
	speakerRunners[grMarkerSinkOracle] = runGRMarkerSink
}
