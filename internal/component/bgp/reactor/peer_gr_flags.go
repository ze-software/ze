// Design: docs/guide/graceful-restart.md -- what Ze advertises in the GR capability
// RFC: standards/rfc/short/rfc4724.md
// Related: peer.go -- pluginCapabilitySnapshot, the one caller
// Related: internal/component/bgp/grmarker -- the two bit edits this chooses between

package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/grmarker"
	"github.com/ze-software/ze/internal/component/plugin"
)

// restartFlagsFor applies the two Restarting Speaker bits of the RFC 4724
// Graceful Restart capability to the payload a plugin built.
//
// Neither bit can be built with the payload. parseGRCapValue
// (internal/component/bgp/plugins/gr/gr_capability.go) runs when the
// configuration is loaded, and both bits report on a restart that the daemon
// learns about afterwards, from the marker and from the forwarding plane. So
// the payload carries the configured facts and this carries the runtime ones.
//
// Each bit has its own condition, because a restart that was not planned sets the
// first one and proves nothing for the second:
//
//   - restarted sets the Restart State bit. RFC 4724 Section 3: "When set (value
//     1), this bit indicates that the BGP speaker has restarted". No time limits
//     it (Reactor.owesRestartState).
//   - inRestartWindow and forwardingPreserved together set the Forwarding State
//     bit. RFC 4724 Section 4.1: it "can be set only if the forwarding state has
//     indeed been preserved for that address family during the restart". The
//     window is that of a planned restart, so a cold start, a crash and a kill
//     have none. The plugin that owns the forwarding plane answers the second
//     (registry.ForwardingStatePreserved). It does not end with the first bit:
//
// RFC 4724 Section 4.2: "The presence and the setting of the "Forwarding State" bit for an address family depend upon the actual forwarding state and configuration."
func restartFlagsFor(caps []plugin.InjectedCapability, restarted, inRestartWindow, forwardingPreserved bool) []plugin.InjectedCapability {
	if restarted {
		caps = grmarker.SetRBit(caps)
	}
	if inRestartWindow && forwardingPreserved {
		caps = grmarker.SetFBit(caps)
	}
	return caps
}
