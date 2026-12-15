// Design: docs/architecture/testing/interop.md -- FRR route-refresh scenario.
package bgp

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/le/interoplab"
)

func init() {
	specialCheckers[routeRefreshScenario] = checkRouteRefreshFRR
	registerPeerPreparation(routeRefreshScenario, prepareRouteRefreshPeers)
}

func prepareRouteRefreshPeers(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
	return prepareCapturePeer(peers, refreshCapture)
}

// prepareCapturePeer has the Ze container start capture before it starts Ze,
// so the capture holds the session from its first SYN.
func prepareCapturePeer(peers []interoplab.PeerConfig, capture packetCapture) ([]interoplab.PeerConfig, error) {
	index := slices.IndexFunc(peers, func(peer interoplab.PeerConfig) bool { return peer.Name == "ze" })
	if index < 0 {
		return peers, errors.New("refresh scenario has no Ze capture peer")
	}
	prestart, err := capture.prestart()
	if err != nil {
		return peers, err
	}
	peers[index].Prestart += prestart
	return peers, nil
}
