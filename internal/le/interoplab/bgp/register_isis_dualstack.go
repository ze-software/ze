// Design: docs/architecture/testing/interop.md -- IS-IS IPv6 reachability at FRR.
// Related: prepare_isis_dualstack.go -- the preparation registered here.
package bgp

func init() {
	registerPeerPreparation(isisDualStackScenario, prepareISISDualStackPeers)
}
