// Design: docs/architecture/testing/interop.md -- FRR enhanced refresh received-count scenario.
package bgp

import "github.com/ze-software/ze/internal/le/interoplab"

func init() {
	specialCheckers[enhancedRefreshCountScenario] = checkEnhancedRefreshCountFRR
	registerPeerPreparation(enhancedRefreshCountScenario, func(peers []interoplab.PeerConfig, _ string) ([]interoplab.PeerConfig, error) {
		return prepareCapturePeer(peers, enhancedRefreshCapture)
	})
}
