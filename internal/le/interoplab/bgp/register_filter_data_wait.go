// Design: docs/architecture/testing/interop.md -- registration of the filter-data wait scenarios.
// Related: check_filter_data_wait.go -- the checkers this file registers.
// Related: prepare_filter_data_wait.go -- starts the first capture before Ze.
// Related: prepare.go -- scenarioHostAddresses, addHostAddresses.
package bgp

// One BIRD holds both sessions, so the listen-range member needs an address of
// its own. FRR runs one container for each session.
func init() {
	specialCheckers[scenarioFilterDataWaitFRR] = checkFilterDataWaitFRR
	specialCheckers[scenarioFilterDataWaitBIRD] = checkFilterDataWaitBIRD
	registerPeerPreparation(scenarioFilterDataWaitFRR, prepareFilterDataWait)
	registerPeerPreparation(scenarioFilterDataWaitBIRD, prepareFilterDataWait)
	scenarioHostAddresses[scenarioFilterDataWaitBIRD] = []hostAddress{{peer: peerBIRD, host: filterWaitBIRDMemberHost}}
}
