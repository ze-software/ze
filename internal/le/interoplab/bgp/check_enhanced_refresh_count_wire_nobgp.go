// Design: docs/architecture/testing/interop.md -- a peer's received route count across an FRR enhanced route refresh.
// Related: check_enhanced_refresh_count_wire.go -- the wire check itself, behind the same gate.
//
// The enhanced refresh count check decodes OPEN, UPDATE and ROUTE-REFRESH
// frames with the BGP engine's own message codec, which feature-gates.txt
// keeps behind ze_bgp. A build without that tag has no decoder, so the check
// fails and says why rather than letting the scenario pass with the refresh
// exchange unread.

//go:build !ze_bgp

package bgp

import "errors"

// errEnhancedRefreshCountWireNeedsBGP is what the wire check answers without the BGP gate.
var errEnhancedRefreshCountWireNeedsBGP = errors.New("interop-bgp " + enhancedRefreshCountScenario + ": this binary is built without ze_bgp, so it carries no BGP message decoder and cannot inspect the refresh exchange; rebuild it with the ze_bgp tag, which the launcher's own build carries, and run ./le test integration interop")

func enhancedRefreshEoRRSent(_ []delayOpenMessage) (bool, error) {
	return false, errEnhancedRefreshCountWireNeedsBGP
}

func requireEnhancedRefreshCountExchange(_, _ []delayOpenMessage) error {
	return errEnhancedRefreshCountWireNeedsBGP
}
