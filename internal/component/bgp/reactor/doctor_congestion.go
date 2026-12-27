// Design: docs/architecture/forward-congestion-pool.md -- the destination that cannot keep up with forwarded UPDATEs.
package reactor

import (
	"net/netip"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// A connection's forwarding condition lives separately from its session.
// Doctor can still name a failed writer after the session has gone away,
// without retaining its socket or queue. A later Established connection
// publishes a fresh condition, so a delayed old writer cannot overwrite it.
type forwardCondition struct {
	writeFailed atomic.Bool
	tornDown    atomic.Bool
}

// forwardCongestionFinding snapshots the full address/port worker. Overflow
// depth alone misses a full channel that has yet to queue its first overflow.
func (fp *fwdPool) forwardCongestionFinding(key netip.AddrPort, peer *Peer) (diagnostic.Diagnostic, bool) {
	var depth int
	var congested bool
	if fp != nil {
		fp.mu.RLock()
		if worker := fp.workers[fwdKey{instance: peer.networkInstance(), peerAddr: key}]; worker != nil {
			worker.overflowMu.Lock()
			depth, congested = len(worker.overflow), worker.congested
			worker.overflowMu.Unlock()
		}
		fp.mu.RUnlock()
	}
	status := peer.establishedForwardCondition.Load()
	var reason string
	switch {
	case status != nil && status.tornDown.Load():
		reason = "the connection was closed because forwarding was congested"
	case status != nil && status.writeFailed.Load():
		reason = "the connection failed while writing forwarded routes"
	case congested || depth > 0:
		reason = "the destination writer is falling behind"
	default:
		return diagnostic.Diagnostic{}, false
	}
	var message textbuf.Buffer
	message.Str("BGP peer ").Str(key.String())
	if inst := peer.networkInstance(); inst != "" {
		message.Str(" in network instance ").Str(inst)
	}
	message.Str(": ").Str(reason).Str(". Forward overflow depth: ").Int(int64(depth)).Byte('.')
	return diagnostic.Diagnostic{Code: codeDoctorBGPPeerCongested, Severity: diagnostic.SeverityWarning,
		Message: message.String(), Fix: peerShowFixInInstance(peer.networkInstance(), peer.addrString)}, true
}
