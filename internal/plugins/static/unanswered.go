// Design: docs/architecture/static-routes.md -- a data plane that does not answer
// Related: inject.go -- the route manager, whose passes this file bounds
// Related: locrib.go -- applyProgrammed and withdrawProgrammed, which send through sendLocked
// Related: restored.go -- the pass after a VPP reconnect
// Related: metrics.go -- the counter of missing answers

package static

import (
	"errors"
	"maps"
	"slices"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// unansweredSubject is the report-bus subject of doctorCodeVPPTimeout. There is
// one VPP, so there is one warning, and its message names the routes.
const unansweredSubject = "vpp-reply"

// unansweredNamesMax bounds the routes the warning names. The others are
// counted, and `show rib static | skipped` lists them.
const unansweredNamesMax = 5

// abandonedFix removes what a VPP that Ze no longer programs may still hold.
const abandonedFix = "sudo systemctl restart 'ze-vpp@*.service'"

// unansweredRoutes records what a silent VPP leaves open. Its fields are
// guarded by routeManager.mu, apart from refused.
//
// A pass is one hold of routeManager.mu that can send routes: a commit, a VPP
// reconnect, a BFD or device event, the plugin stop. It starts with
// beginPassLocked and ends with endPassLocked.
type unansweredRoutes struct {
	// silent is true once a request of this pass got no answer: VPP was silent,
	// or its connection is gone. Each request to a silent VPP waits for the whole
	// reply timeout, so the pass sends no other.
	silent bool
	// routes holds each named-table route whose last change VPP did not
	// confirm: VPP can hold the old route, the new one, or none. A route that
	// left the configuration stays here until VPP confirms that it is gone.
	routes map[routeKey]staticRoute
	// reported is the message of the warning on the report bus, or "" while
	// there is no warning.
	reported string
	// abandoned is true when static forgot open routes because the interface
	// backend changed, so the warning goes away without an answer of VPP. The
	// next raise resets it.
	abandoned bool
	// refused is set when the daemon did not take the last raise or clear, so
	// the next pass sends that report again. The report queue's worker sets it.
	refused atomic.Bool
}

// beginPassLocked starts a pass, which asks VPP again whatever the previous
// pass met. The caller MUST call endPassLocked before it releases rm.mu.
func (rm *routeManager) beginPassLocked() {
	rm.unanswered.silent = false
}

// endPassLocked ends a pass and brings the warning on the report bus in line
// with the routes that are still open. MUST follow beginPassLocked.
func (rm *routeManager) endPassLocked() {
	rm.reportUnansweredLocked()
}

// sendLocked sends one named-table route to the data plane, or its withdrawal.
// After one request got no answer, it refuses the rest of the pass with
// errBackendNotAsked: 100 routes would otherwise hold rm.mu for 100 timeouts.
//
// REQUIRES: the caller holds rm.mu, inside a pass.
func (rm *routeManager) sendLocked(r staticRoute, withdraw bool) error {
	key := routeKey{table: r.Table, prefix: r.Prefix}
	be, err := rm.ensureBackendLocked()
	if err != nil {
		// Static withdraws only a route that VPP had or could have. With no
		// channel to ask on, VPP can still have it.
		if withdraw && rm.dataPlane == dataPlaneVPP {
			rm.unanswered.routes[key] = r
		}
		return err
	}
	if rm.unanswered.silent {
		rm.unanswered.routes[key] = r
		return errBackendNotAsked
	}
	if withdraw {
		err = be.removeRoute(r)
	} else {
		err = be.applyRoute(r)
	}
	if unanswered(err) {
		rm.unanswered.silent = true
		rm.unanswered.routes[key] = r
		if errors.Is(err, errBackendReplyTimeout) {
			countReplyTimeout()
		}
		return err
	}
	if err == nil {
		delete(rm.unanswered.routes, key)
		return nil
	}
	// A refused withdrawal is an answer, and there is nothing else to send. A
	// refused route says nothing about what an earlier unanswered request left,
	// so withdrawUnansweredLocked still removes that.
	if withdraw {
		delete(rm.unanswered.routes, key)
	}
	return err
}

// confirmedLocked reports whether VPP confirmed the last change of key.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) confirmedLocked(key routeKey) bool {
	_, open := rm.unanswered.routes[key]
	return !open
}

// unanswered reports whether err leaves the state of a route in VPP unknown:
// VPP did not answer for it, the connection to VPP is gone, or static did not
// ask because an earlier request met one of these.
func unanswered(err error) bool {
	return errors.Is(err, errBackendReplyTimeout) || errors.Is(err, errBackendLost) || errors.Is(err, errBackendNotAsked)
}

// reprogramLocked programs a route static already holds, after an event or to
// send it again. When VPP does not answer, the route is listed as skipped with
// the reason, and rs stays in rm.routes: its BFD sessions and link watches go
// on, so a later resend leaves out a next hop that BFD holds down.
//
// REQUIRES: the caller holds rm.mu, inside a pass.
func (rm *routeManager) reprogramLocked(rs *routeState) error {
	key := routeKey{table: rs.route.Table, prefix: rs.route.Prefix}
	err := rm.programRouteLocked(rs)
	if err == nil {
		err = rm.withdrawLeftoverLocked(key)
	}
	if err == nil {
		delete(rm.skipped, key)
		return nil
	}
	if unanswered(err) {
		rm.skipped[key] = skippedRoute{route: rs.route, reason: err.Error()}
	}
	return err
}

// withdrawLeftoverLocked removes the route of key from VPP when it is still open
// after programRouteLocked succeeded. That is a route with no active next hop,
// which Ze did not count as installed and VPP can still have. A refusal is an
// answer: there is nothing else to remove, so it is logged and not returned.
//
// REQUIRES: the caller holds rm.mu, inside a pass.
func (rm *routeManager) withdrawLeftoverLocked(key routeKey) error {
	if rm.confirmedLocked(key) {
		return nil
	}
	r := rm.unanswered.routes[key]
	err := rm.withdrawProgrammed(r)
	if err == nil {
		return nil
	}
	logger().Warn("static: VPP may still have a route that has no active next hop",
		"code", doctorCodeVPPTimeout, "prefix", r.Prefix, "table", r.Table, "error", err, "fix", reinstallFix)
	if rm.confirmedLocked(key) {
		return nil
	}
	return err
}

// sendAgainLocked sends a route static already holds once more, and reports
// whether its state in rm.routes stands. It does not when the route was refused:
// the caller MUST then apply the route in full (applyRouteLocked).
//
// REQUIRES: the caller holds rm.mu, inside a pass.
func (rm *routeManager) sendAgainLocked(rs *routeState) bool {
	err := rm.reprogramLocked(rs)
	if err == nil {
		return true
	}
	return unanswered(err)
}

// withdrawUnansweredLocked removes from VPP each open route Ze does not want
// there: one that left the configuration, or that is skipped. A commit, a
// reconnect and the stop call it after they sent every route, which settles each
// open route Ze does want. A BFD or device event MUST NOT call it: that event
// sends only the routes it changes, and the others can still be wanted.
//
// REQUIRES: the caller holds rm.mu, inside a pass.
func (rm *routeManager) withdrawUnansweredLocked() {
	if rm.unanswered.silent {
		return
	}
	snapshot := maps.Clone(rm.unanswered.routes)
	for key := range snapshot {
		r := snapshot[key]
		if rs := rm.routes[key]; rs != nil {
			if rs.programmed != nil {
				continue
			}
		}
		err := rm.withdrawProgrammed(r)
		if err == nil {
			continue
		}
		logger().Warn("static: VPP may still have a route that Ze does not want there",
			"code", doctorCodeVPPTimeout, "prefix", r.Prefix, "table", r.Table, "error", err, "fix", reinstallFix)
		if !rm.confirmedLocked(key) {
			// VPP is silent or not connected, so the others would fail too.
			return
		}
	}
}

// abandonUnansweredLocked forgets the open routes when the interface backend
// changes, because static no longer talks to the data plane that can hold them.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) abandonUnansweredLocked() {
	rm.unanswered.silent = false
	if len(rm.unanswered.routes) == 0 {
		return
	}
	logger().Warn("static: the interface backend changed before VPP confirmed that these routes are gone, so VPP may still have them",
		"code", doctorCodeVPPTimeout, "routes", rm.unansweredNamesLocked(), "fix", abandonedFix)
	clear(rm.unanswered.routes)
	rm.unanswered.abandoned = true
}

// unansweredNamesLocked names the open routes in a fixed order, at most
// unansweredNamesMax of them, then the number of the others.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) unansweredNamesLocked() string {
	names := make([]string, 0, len(rm.unanswered.routes))
	for key := range rm.unanswered.routes {
		r := rm.unanswered.routes[key]
		var name textbuf.Buffer
		name.Str(r.Prefix.String()).Str(" in table ")
		if r.TableName == "" {
			name.Uint32(r.Table)
		} else {
			name.Str(r.TableName)
		}
		names = append(names, name.String())
	}
	slices.Sort(names)

	var tb textbuf.Buffer
	for i, name := range names[:min(len(names), unansweredNamesMax)] {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str(name)
	}
	if others := len(names) - unansweredNamesMax; others > 0 {
		tb.Str(", and ").Int(int64(others)).Str(" more")
	}
	return tb.String()
}

// reportUnansweredLocked raises doctorCodeVPPTimeout while a route is open,
// again when the routes change, and clears it once none is open: VPP confirmed
// them all, or static forgot them (abandonUnansweredLocked). Only a static in
// the daemon's process meets this: a forked one has no VPP connection, and
// raises doctorCodeVPPChannel instead.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) reportUnansweredLocked() {
	message := ""
	if len(rm.unanswered.routes) > 0 {
		message = report.FitMessage("VPP did not answer, so Ze does not know if VPP has the configured state of these static routes: " +
			rm.unansweredNamesLocked() + ". Traffic for them can be lost or take an old path. When VPP answers again, restart the static plugin to send them again")
	}
	refused := rm.unanswered.refused.Swap(false)
	if message == rm.unanswered.reported {
		if !refused {
			return
		}
	}
	rm.unanswered.reported = message

	failed := func(err error) {
		rm.unanswered.refused.Store(true)
		logger().Warn("static: the daemon did not take the report about VPP answers",
			"code", doctorCodeVPPTimeout, "error", err, "fix", reinstallFix)
	}
	if message == "" {
		queueErr := rm.issues.ClearWarning(doctorCodeVPPTimeout, unansweredSubject, failed)
		if queueErr != nil {
			rm.unanswered.refused.Store(true)
		}
		outcome := "static: VPP confirmed every static route it had left unanswered"
		if rm.unanswered.abandoned {
			outcome = "static: the warning about VPP answers is cleared, because static no longer programs routes in VPP"
		}
		logger().Info(outcome, issuequeue.Outcome(queueErr))
		return
	}
	rm.unanswered.abandoned = false
	queueErr := rm.issues.RaiseWarning(doctorCodeVPPTimeout, unansweredSubject, message, reinstallFix, failed)
	if queueErr != nil {
		rm.unanswered.refused.Store(true)
	}
	logger().Error("static: VPP did not answer, so static routes in named tables are not as configured",
		"code", doctorCodeVPPTimeout, "routes", rm.unansweredNamesLocked(), "count", len(rm.unanswered.routes),
		"fix", reinstallFix, issuequeue.Outcome(queueErr))
}
