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
const abandonedFix = "systemctl restart vpp"

// unansweredRoutes records what a silent VPP leaves open. Its fields are
// guarded by routeManager.mu, apart from refused.
//
// A pass is one hold of routeManager.mu that can send routes: a commit, a VPP
// reconnect, a BFD or device event, the plugin stop. It starts with
// beginPassLocked and ends with endPassLocked.
type unansweredRoutes struct {
	// silent is true once VPP left a request of this pass unanswered. Every
	// request waits for the whole reply timeout, so the pass sends no other.
	silent bool
	// routes holds each named-table route whose last change VPP did not
	// confirm: VPP can hold the old route, the new one, or none. A route that
	// left the configuration stays here until VPP confirms that it is gone.
	routes map[routeKey]staticRoute
	// reported is the message of the warning on the report bus, or "" while
	// there is no warning.
	reported string
	// refused is set when the daemon did not take the last raise or clear, so
	// the next pass sends it again. The report queue's worker sets it.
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
// After VPP leaves one request unanswered, it refuses the rest of the pass with
// errBackendNotAsked: 100 routes would otherwise hold rm.mu for 100 timeouts.
//
// REQUIRES: the caller holds rm.mu, inside a pass.
func (rm *routeManager) sendLocked(r staticRoute, withdraw bool) error {
	be, err := rm.ensureBackendLocked()
	if err != nil {
		return err
	}
	key := routeKey{table: r.Table, prefix: r.Prefix}
	if rm.unanswered.silent {
		rm.unanswered.routes[key] = r
		return errBackendNotAsked
	}
	if withdraw {
		err = be.removeRoute(r)
	} else {
		err = be.applyRoute(r)
	}
	if errors.Is(err, errBackendReplyTimeout) {
		rm.unanswered.silent = true
		rm.unanswered.routes[key] = r
		countReplyTimeout()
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

// withdrawUnansweredLocked removes from VPP each open route Ze does not want
// there: one that left the configuration, or that is skipped. A pass calls it
// after it sent its own routes, which settle every open route Ze does want.
//
// REQUIRES: the caller holds rm.mu, inside a pass.
func (rm *routeManager) withdrawUnansweredLocked() {
	if rm.unanswered.silent {
		return
	}
	for key, r := range maps.Clone(rm.unanswered.routes) {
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
}

// unansweredNamesLocked names the open routes in a fixed order, at most
// unansweredNamesMax of them, then the number of the others.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) unansweredNamesLocked() string {
	names := make([]string, 0, len(rm.unanswered.routes))
	for _, r := range rm.unanswered.routes {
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
// again when the routes change, and clears it once VPP confirmed them all. It
// goes through the SDK queue, so it reaches the daemon from a forked static too.
//
// REQUIRES: the caller holds rm.mu.
func (rm *routeManager) reportUnansweredLocked() {
	message := ""
	if len(rm.unanswered.routes) > 0 {
		message = report.FitMessage("VPP did not answer in time, so Ze does not know if VPP has the configured state of these static routes: " +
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
		logger().Info("static: VPP confirmed every static route it had left unanswered", issuequeue.Outcome(queueErr))
		return
	}
	queueErr := rm.issues.RaiseWarning(doctorCodeVPPTimeout, unansweredSubject, message, reinstallFix, failed)
	if queueErr != nil {
		rm.unanswered.refused.Store(true)
	}
	logger().Error("static: VPP did not answer, so static routes in named tables are not as configured",
		"code", doctorCodeVPPTimeout, "routes", rm.unansweredNamesLocked(), "count", len(rm.unanswered.routes),
		"fix", reinstallFix, issuequeue.Outcome(queueErr))
}
