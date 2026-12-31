// Design: docs/architecture/fib/fib-vpp-route-ownership.md -- the record of the routes that failed
// Related: fibvpp.go -- processEvent records the outcome of each change, showInstalled lists the failures
// Related: reply_timeout.go -- the errors a request that VPP refused or left unanswered returns
// Related: routesource.go -- claim, which keeps a wanted route out of the sweep
// Related: doctor_reply_timeout.go -- the fib-vpp-route-failures check reports this record
//
// sysrib publishes a best route once, so a route that fails here is not sent to
// VPP again until sysrib publishes it again or VPP reconnects. The writer
// records it, so `ze show fib vpp` and `ze show doctor` name it until then.
package fibvpp

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/core"

	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/opererr"
)

// failureReason is why VPP does not hold a route as Ze wants it.
type failureReason uint8

const (
	failureUnspecified failureReason = iota
	// failureUnanswered is a request VPP did not answer, or one that was not
	// sent because the connection is gone.
	failureUnanswered
	// failureRefused is a request VPP answered with an error.
	failureRefused
	// failureNotCarriedOut is a change fib-vpp stopped before VPP decided it.
	failureNotCarriedOut
)

// errSRv6Reconciliation marks the changes of a batch that were not carried out
// because SRv6 ownership could not be reconciled with VPP.
var errSRv6Reconciliation = errors.New("SRv6 ownership reconciliation failed")

// routeFailure is one route VPP does not hold as Ze wants it.
type routeFailure struct {
	reason     failureReason
	err        error
	interfaces []string
	// nextHop and mpls are what the failed change asked for.
	nextHop string
	mpls    bool
	// withdrawn is true when the failed change was a withdrawal.
	withdrawn bool
	// mayHold is true when VPP can hold some version of the route.
	mayHold bool
	// firstFailed records when this route first entered routeFailures until cleared.
	firstFailed time.Time
}

func collectChangeInterfaces(c *vppChange) []string {
	if c == nil {
		return nil
	}
	var out []string
	add := func(name string) {
		if name == "" {
			return
		}
		if slices.Contains(out, name) {
			return
		}
		out = append(out, name)
	}
	add(c.Interface)
	for i := range c.ECMPPaths {
		add(c.ECMPPaths[i].Interface)
	}
	for i := range c.Backup {
		add(c.Backup[i].Interface)
	}
	return out
}

// failureReasonOf sorts err, the error of a change, into one of the reasons.
func failureReasonOf(err error) failureReason {
	if errors.Is(err, errConnectionLost) {
		return failureUnanswered
	}
	// A reconciliation that VPP left unanswered says nothing of this route,
	// which VPP was not asked for.
	if errors.Is(err, errSRv6Reconciliation) {
		return failureNotCarriedOut
	}
	if errors.Is(err, core.ErrReplyTimeout) {
		return failureUnanswered
	}
	if _, refused := errors.AsType[api.VPPApiError](err); refused {
		return failureRefused
	}
	return failureNotCarriedOut
}

// changePossible reports whether VPP can have made the change that failed with
// err: it was sent, and no answer says what became of it.
func changePossible(err error) bool {
	if errors.Is(err, errSRv6Reconciliation) {
		return false
	}
	if errors.Is(err, errVPPMutationUncertain) {
		return true
	}
	return errors.Is(err, core.ErrReplyTimeout)
}

// text says why the route failed, for `ze show fib vpp` and the doctor finding.
func (r *routeFailure) text() string {
	switch r.reason {
	case failureUnanswered:
		return "VPP did not answer, so Ze does not know if VPP has this route"
	case failureRefused:
		if r.withdrawn {
			return "VPP refused to remove the route: " + failureCause(r.err)
		}
		return "VPP refused the route: " + failureCause(r.err)
	case failureNotCarriedOut:
		if r.withdrawn {
			return "fib-vpp could not carry the withdrawal of the route out: " + failureCause(r.err)
		}
		return "fib-vpp could not carry the route out: " + failureCause(r.err)
	case failureUnspecified:
		panic("BUG: route failure recorded without a reason")
	default:
		panic("BUG: unknown route failure reason")
	}
}

// failureCause is the one-line text of err. An operator error carries its own
// fix on further lines, which the doctor finding replaces.
func failureCause(err error) string {
	if operator, ok := errors.AsType[*opererr.Error](err); ok {
		return operator.Problem()
	}
	return err.Error()
}

// noteOutcomeLocked records err, the outcome of c, for `ze show fib vpp` and the
// fib-vpp-route-failures check. A nil err drops the record of the route: VPP now
// holds what Ze wants. Caller MUST hold f.mu.
func (f *fibVPP) noteOutcomeLocked(c *vppChange, err error) {
	key := c.key()
	if err == nil {
		delete(f.routeFailures, key)
		return
	}
	prev, existed := f.routeFailures[key]
	firstFailed := f.nowTime()
	if existed {
		if !prev.firstFailed.IsZero() {
			firstFailed = prev.firstFailed
		}
	}
	failure := routeFailure{
		reason:      failureReasonOf(err),
		err:         err,
		interfaces:  collectChangeInterfaces(c),
		mpls:        c.singlePathPush(),
		mayHold:     f.mayHoldLocked(key),
		firstFailed: firstFailed,
	}
	if c.NextHop.IsValid() {
		failure.nextHop = c.NextHop.String()
	}
	switch c.Action.Verb() {
	case routeaction.VerbInstall, routeaction.VerbReplace:
		if f.claimLeftoverLocked(c) {
			failure.mayHold = true
		}
		if changePossible(err) {
			failure.mayHold = true
		}
	case routeaction.VerbRemove:
		if !failure.mayHold {
			// VPP never held the route, so the withdrawal leaves nothing behind.
			delete(f.routeFailures, key)
			return
		}
		failure.withdrawn = true
	case routeaction.VerbSkip:
		return // an unknown action asks nothing of VPP
	default:
		panic("BUG: invalid normalized route verb")
	}
	if f.routeFailures == nil {
		f.routeFailures = make(map[srv6RouteKey]routeFailure)
	}
	f.routeFailures[key] = failure
}

// mayHoldLocked reports whether VPP can hold a version of the route at key: one
// this writer installed, or one an earlier failure left in doubt. Caller MUST
// hold f.mu.
func (f *fibVPP) mayHoldLocked(key srv6RouteKey) bool {
	if _, found := f.installed[key]; found {
		return true
	}
	if f.mplsInstalled[key] {
		return true
	}
	if f.srv6Installed[key] {
		return true
	}
	return f.routeFailures[key].mayHold
}

// claimLeftoverLocked takes the route c wants out of what the sweep removes, and
// reports whether a previous run left it in VPP. sysrib still wants the route,
// so what VPP holds for it is better than nothing. A route with a SID is not
// claimed: steering hides an IP route that was left behind, and only the sweep
// removes it. Caller MUST hold f.mu.
func (f *fibVPP) claimLeftoverLocked(c *vppChange) bool {
	if c.SRv6SID.IsValid() {
		return false
	}
	if f.routes == nil {
		return false
	}
	key := c.key()
	return f.routes.claim(ipRouteKey{table: key.table, prefix: key.prefix})
}

// failRestLocked records err as the outcome of every change in changes, none of
// which is sent to VPP, and returns how many routes that is. Caller MUST hold
// f.mu.
func (f *fibVPP) failRestLocked(changes []incomingChange, err error) int {
	failed := 0
	for i := range changes {
		c, ok := f.acceptChangeLocked(&changes[i])
		if !ok {
			continue
		}
		f.noteOutcomeLocked(&c, err)
		failed++
	}
	return failed
}

// reconciliationFailedLocked ends a batch at changes[0], because err says that
// SRv6 ownership could not be reconciled. The routes VPP holds stay as they are.
// Caller MUST hold f.mu.
func (f *fibVPP) reconciliationFailedLocked(changes []incomingChange, err error) {
	f.srv6RestoreErr = err
	failed := f.failRestLocked(changes, fmt.Errorf("%w: %w", errSRv6Reconciliation, err))
	logger().Error("fib-vpp: SRv6 ownership reconciliation failed; preserving forwarding; run 'ze show doctor' for the fix",
		"error", err, "routes-not-sent", failed, "code", codeSRv6Refused)
}

// connectionLostLocked ends a batch before changes, because the connection to
// VPP is gone: each request would only wait for an answer that cannot come. The
// next writer opens with a replay of every route. Caller MUST hold f.mu.
func (f *fibVPP) connectionLostLocked(changes []incomingChange) {
	failed := f.failRestLocked(changes, errConnectionLost)
	logger().Error("fib-vpp: the connection to VPP is gone, so the rest of the routes were not sent; "+
		"run 'ze show doctor' to see whether VPP is answering", "routes-not-sent", failed, "code", codeRouteFailed)
}
