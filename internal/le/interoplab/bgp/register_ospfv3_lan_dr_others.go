// Design: docs/architecture/testing/interop.md -- the OSPFv3 LAN scenario with four routers.
// Related: check_ospfv3_lan_dr_others.go -- the checker it registers.
// Related: prepare_best_route_transit.go -- bestRouteTransitCopyPeer, which adds the third FRR.
package bgp

import "github.com/ze-software/ze/internal/le/interoplab"

const (
	ospfv3LANDROthersScenario = "ospfv3-lan-dr-others-frr"
	peerFRROther              = "frr-other"
)

func init() {
	specialCheckers[ospfv3LANDROthersScenario] = checkOSPFv3LANDROthers
	registerPeerPreparation(ospfv3LANDROthersScenario, func(peers []interoplab.PeerConfig, directory string) ([]interoplab.PeerConfig, error) {
		return bestRouteTransitCopyPeer(peers, directory, peerFRR, peerFRROther, "frr-other.conf", frrConfigPath, 14)
	})
}
