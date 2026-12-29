// Design: docs/architecture/plugin/rib-storage-design.md -- request bgp rib query-retained, what Graceful Restart retains of one address
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, the stale routes of a peer
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, how long a stale route is retained
// Related: rib.go -- commandDecls declaring ribevents.QueryRetainedCommand, and peerGRState
// Related: rib_commands.go -- markStaleCommand and purgeStaleCommand, which write what this command counts
package rib

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// operatorShowRetained is the operator's command for what query-retained counts.
const operatorShowRetained = "show rib bgp | received | status"

// queryRetainedCommand handles the hidden internal command
// "request bgp rib query-retained <peer>". It changes nothing.
func (r *RIBManager) queryRetainedCommand(_ string, args []string) (string, any, error) {
	peer, err := parseQueryRetainedArgs(args)
	if err != nil {
		return statusError, nil, err
	}
	answer, err := r.retainedAtAddress(peer)
	if err != nil {
		return statusError, nil, err
	}
	return statusDone, answer, nil
}

// parseQueryRetainedArgs parses "<peer>".
func parseQueryRetainedArgs(args []string) (netip.Addr, error) {
	var problem textbuf.Buffer
	problem.Str(ribevents.QueryRetainedCommand)
	const why = "The RIB finds the retained routes of a peer by the IP address of that peer."
	if len(args) != 1 {
		problem.Str(" takes one argument, the address of a peer, and was given ").Int(int64(len(args)))
		return netip.Addr{}, opererr.New(problem.String(), why, "ze "+operatorShowRetained)
	}
	peer, err := netip.ParseAddr(args[0])
	if err != nil {
		problem.Str(": invalid peer address ").Quoted(args[0]).Str(" (expected an IP address)")
		return netip.Addr{}, opererr.New(problem.String(), why, "ze "+operatorShowRetained)
	}
	return peer, nil
}

// retainedAtAddress counts the stale received routes of the owners at address
// that purgeStaleRoutes purges. A GR cycle alone retains no route: an operator's
// purge leaves the cycle that bgp-gr opened, with nothing in it.
//
// StaleCount visits each route those owners hold and builds no row. peerMu is
// held for reading meanwhile, as ribSummary holds it, so a purge is seen whole or
// not at all. A RIB that is stopping refuses: its routes are being released, and
// zero would say that nothing is retained. The caller MUST NOT hold peerMu.
func (r *RIBManager) retainedAtAddress(address netip.Addr) (ribevents.RetainedAnswer, error) {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	if r.stopping {
		return ribevents.RetainedAnswer{}, errRIBStopped
	}
	var stale uint64
	for _, owner := range r.sourceOwnersAtAddressLocked(address) {
		if routes := r.bgpPeers[owner]; routes != nil {
			stale += uint64(routes.StaleCount())
		}
	}
	return ribevents.RetainedAnswer{StaleRoutes: &stale}, nil
}
