// Design: docs/architecture/testing/interop.md -- OSPFv3 Segment Routing against freeRouter.
// Related: check_ospfv3_sr_freertr.go -- the checker and the preparation registered here.
package bgp

func init() {
	specialCheckers[ospfv3SRScenario] = checkOSPFv3SRLabels
	registerPeerPreparation(ospfv3SRScenario, prepareOSPFv3SRFreeRtr)
}
