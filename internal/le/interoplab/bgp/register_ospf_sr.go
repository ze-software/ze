// Design: docs/architecture/testing/interop.md -- labelled traffic to Ze's own Prefix-SID.
// Related: prepare_sr_own_sid.go -- the preparation registered here.
package bgp

func init() {
	registerPeerPreparation(ospfSRScenario, prepareOSPFSR)
}
