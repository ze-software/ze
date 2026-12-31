// Design: docs/guide/graceful-restart.md -- what Ze advertises in the GR capability
// RFC: standards/rfc/short/rfc4724.md
// RFC: standards/rfc/short/rfc9494.md
// Related: peer.go -- pluginCapabilitySnapshot, the one caller
// Related: restart_start.go -- owesRestartState, the condition of the Restart State bit
// Related: ../retainedroutes/start.go -- Start, the evidence that forwardingStateKept reads
// Related: internal/component/bgp/grmarker -- the two bit edits this chooses between

package reactor

import (
	"log/slog"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/grmarker"
	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// restartLogger answers the logger of graceful restart. Tests replace it.
var restartLogger = func() *slog.Logger { return slogutil.Logger("bgp.gr") }

const deviceMadeAgain = "the VRF device of the network instance was made again"

// restartFlagsFor applies the bits that report on a restart of Ze to the
// capabilities a plugin built for one OPEN: the Restart State bit of code 64, and
// the Forwarding State bit of each family in code 64 and in code 71.
//
// No bit can be built with the payload. parseGRCapValue
// (internal/component/bgp/plugins/gr/gr_capability.go) runs when the
// configuration is loaded, and the bits report on a restart that the daemon
// learns about afterwards. So the payload carries the configured facts and this
// adds the runtime ones. It clears no bit.
//
// Each bit has its own condition, because a restart that was not planned sets the
// first one and proves nothing for the second. RFC 4724 Section 3: "When set (value
// 1), this bit indicates that the BGP speaker has restarted". No time limits it
// (owesRestartState).
//
// A family has one answer for both capabilities. RFC 9494 Section 5: "If the LLGR F bit is set, the corresponding GR F bit should also be set, since to do otherwise would cause the state to be cleared on the Receiving Router per the normal rules of GR"
func (r *Reactor) restartFlagsFor(caps []plugin.InjectedCapability, settings *PeerSettings, now time.Time) []plugin.InjectedCapability {
	owesRestartState := r.owesRestartState(settings)
	if owesRestartState {
		caps = grmarker.SetRBit(caps)
	}
	instance := canonicalInstance(settings.NetworkInstance)
	// The deferral can end between the two capabilities, so each family is judged
	// once.
	answers := make(map[family.Family]bool)
	return grmarker.SetFBit(caps, func(fam family.Family) bool {
		kept, judged := answers[fam]
		if !judged {
			var why string
			kept, why = r.forwardingStateKept(instance, fam, now)
			answers[fam] = kept
			// A peer whose session was back once is not told of the restart again, so
			// a clear bit of a later OPEN has nothing to explain.
			if !kept && owesRestartState {
				r.logForwardingStateClear(instance, fam, why, now)
			}
		}
		return kept
	})
}

// forwardingStateKept decides whether Ze may tell the peers of one network
// instance that the forwarding state of fam survived its restart. When it may not,
// why names the condition that does not hold.
//
// RFC 4724 Section 4.1: "Unless allowed via configuration, the "Forwarding State" bit for an address family in the capability can be set only if the forwarding state has indeed been preserved for that address family during the restart."
// RFC 9494 Section 3.1, on the bit of code 71: "When set (value 1), the bit indicates that the state has been preserved."
//
// So a prediction is not enough. The restart was a planned one and its time is not
// over. The stop recorded its routes on this boot of the kernel. Some forwarding
// plane that runs declares the forwarding table of the family, and each one that
// declares it keeps its routes, because the traffic of the neighbors can enter any of
// them. Every recorded route of that table in this instance is still held. And BGP
// still waits with its route selection for the family, because the routes nobody
// refreshed are removed when that ends. An instance with max-delay 0 waits for nothing and claims nothing.
//
// Unicast and labeled unicast of one address family use one forwarding table. So a
// route that is lost from it clears the bits of both, and so does the end of route
// selection of one of them when it removes a route of the last run.
//
// The VRF device is asked about for each answer, and not only at the start: a
// reload, or its undo, can make the device again with the table it had, and the
// routes of the last run are gone then.
func (r *Reactor) forwardingStateKept(instance string, fam family.Family, now time.Time) (kept bool, why string) {
	until, preserved := r.instanceRestartFlags(instance)
	if !now.Before(until) {
		return false, "no planned restart is open, or its time is over"
	}
	start := r.restartStart
	if start == nil {
		return false, "this start read no record of the last run"
	}
	// Before the record: a router with no such writer never has a record, and the
	// missing record would hide the reason.
	if start.NoWriterKeepsRoutes() {
		return false, "no FIB writer that runs says that it keeps its routes over a restart"
	}
	if losing := start.WritersLosingFamily(fam); len(losing) > 0 {
		var tb textbuf.Buffer
		return false, tb.Str("a FIB writer that runs does not say that it keeps its routes of this address family over a restart: ").Join(losing, ", ").String()
	}
	if !start.RecordValid() {
		return false, "the last run left no valid record of its routes: the kernel booted again, no FIB writer kept the routes at the stop, ze stopped before it had selected its routes after the restart before, or the record could not be written or read"
	}
	// Before the device: preserved is false too where the writers keep no family.
	if !start.FamilyPreserved(fam) {
		return false, "no FIB writer that runs says that it keeps routes of this address family over a restart"
	}
	if !preserved {
		return false, deviceMadeAgain
	}
	if !vrfDeviceKept(instance) {
		return false, deviceMadeAgain
	}
	if lost := start.Lost(instance, fam); lost.Count > 0 {
		var tb textbuf.Buffer
		return false, tb.Str("the forwarding table of this address family no longer holds ").
			Int(int64(lost.Count)).Str(" of the recorded routes, for example ").Str(lost.First.String()).String()
	}
	switch start.StaleState(instance, fam) {
	case retainedroutes.StaleKept:
		return true, ""
	case retainedroutes.StaleSelectionOver:
		return false, "route selection after the restart is over for this address family"
	case retainedroutes.StaleTableSwept:
		return false, "route selection after the restart is over for another address family that uses the same forwarding table, and ze removed routes of the last run from that table"
	case retainedroutes.StaleNeverWaited:
		return false, "bgp update-delay max-delay is 0 for this network instance, so ze put back no route of the last run"
	case retainedroutes.StaleUnspecified:
	}
	panic("BUG: retainedroutes.Start.StaleState gave no answer")
}

// vrfDeviceKept reports whether the table of a network instance is still the one
// that forwarded while ze was down. The default instance has no VRF device to lose.
func vrfDeviceKept(instance string) bool {
	if instance == "" {
		return true
	}
	return networkinstance.InstanceForwardingPreserved(instance)
}

// forwardingClear is one cause of a clear Forwarding State bit.
type forwardingClear struct {
	instance string
	family   family.Family
	why      string
}

// forwardingClearLog is the set of causes that were logged. A restart has few: the
// families of the sessions, and the conditions of forwardingStateKept. The zero
// value is empty. Safe for concurrent use.
type forwardingClearLog struct {
	mu   sync.Mutex
	seen map[forwardingClear]struct{}
}

func (l *forwardingClearLog) first(cause forwardingClear) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, seen := l.seen[cause]; seen {
		return false
	}
	if l.seen == nil {
		l.seen = make(map[forwardingClear]struct{})
	}
	l.seen[cause] = struct{}{}
	return true
}

// logForwardingStateClear says once for each cause why the bit of a family stays
// clear after a planned restart. A start that follows none has nothing to report:
// its bits are clear because nothing was kept. Nor has one whose restart window
// ended: the neighbors gave up the old routes then.
func (r *Reactor) logForwardingStateClear(instance string, fam family.Family, why string, now time.Time) {
	until, _ := r.instanceRestartFlags(instance)
	if !now.Before(until) {
		return
	}
	if !r.forwardingClearLogged.first(forwardingClear{instance: instance, family: fam, why: why}) {
		return
	}
	restartLogger().Info("neighbors are not told that ze kept forwarding this address family over its restart: they drop its old routes when their session is back, and ze sends the routes again",
		"network-instance", metricInstanceLabel(instance), "family", fam.String(), "why", why)
}
