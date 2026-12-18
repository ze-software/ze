// Design: docs/architecture/testing/interop.md -- the Link-Local-only multihop receive scenario.
// Related: check_linklocal_multihop_receive.go -- the checker and the preparation registered here.
package bgp

func init() {
	specialCheckers[linkLocalMultihopReceiveScenario] = checkLinkLocalOnlyMultihopReceive
	registerPeerPreparation(linkLocalMultihopReceiveScenario, prepareLinkLocalMultihopReceive)
}
