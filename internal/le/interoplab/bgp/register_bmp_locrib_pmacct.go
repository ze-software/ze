// Design: docs/architecture/testing/interop.md -- foreign collector Loc-RIB dump order evidence.
package bgp

func init() {
	specialCheckers[scenarioLocRIBPMACCT] = checkBMPLocRIBPMACCT
}
