// Design: docs/architecture/bfd.md -- the problems of the loops of a named network instance
// Related: reopen.go -- the Warn lines these reports go with
// Related: register.go -- bfdDiagnosticCodes, which describes the codes

package bfd

import (
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	// instanceFix shows whether the VRF device of an instance exists.
	instanceFix = "ze show interface"
	// restartFix opens every loop again.
	restartFix = "ze request restart"
	// lookSubject is the subject of a look that failed: it is about every named instance.
	lookSubject = "network instances"
)

// errNoReportQueue answers a raise before runBFDPlugin started the report queue. Only a test
// that builds the state alone meets it.
var errNoReportQueue = errors.New("bfd: no report queue is started")

// reportingTransport is a transport that raises error events of its own.
type reportingTransport interface {
	SetIssueReporter(r transport.IssueReporter)
}

// instanceSubject names the loop of key on the report bus.
func instanceSubject(key loopKey) string { return "vrf " + key.vrf + " " + key.mode.String() }

// reportRefused answers the callback of a report under code that the daemon did not take.
// The line has the code of the loops of an instance, and names the lost report beside it.
func reportRefused(code, subject string) func(error) {
	return func(err error) {
		logger().Warn("bfd: the daemon did not take a report about a network instance",
			"code", instanceLoopCode, "report", code, "subject", subject, "err", err, "fix", "ze show warnings")
	}
}

// raiseInstanceEvent raises something that happened once to a loop of a named instance.
func (r *runtimeState) raiseInstanceEvent(code, subject, message, fix string) error {
	if r.issues == nil {
		return errNoReportQueue
	}
	return r.issues.RaiseError(code, subject, report.FitMessage(message), fix, reportRefused(code, subject))
}

// raiseWaitingInstance raises the warning that a pinned session of key has no VRF device. It
// stands until settleWaitingInstances clears it. The caller MUST hold runtimeStateGuard.
func (r *runtimeState) raiseWaitingInstance(key loopKey, cause error) error {
	r.waitingInstances[key] = true
	if r.issues == nil {
		return errNoReportQueue
	}
	subject := instanceSubject(key)
	return r.issues.RaiseWarning(instanceLoopCode, subject,
		report.FitMessage("the BFD sessions of this network instance are down until its VRF device exists: "+cause.Error()),
		instanceFix, reportRefused(instanceLoopCode, subject))
}

// settleWaitingInstances clears the warning of each instance whose pinned sessions are all
// open, or that has none now. It clears the warning of a failed look too when no pinned session
// of a named instance is left. The caller MUST hold runtimeStateGuard.
func (r *runtimeState) settleWaitingInstances() {
	for key := range r.waitingInstances {
		if r.hasClosedSession(key) {
			continue
		}
		delete(r.waitingInstances, key)
		r.clearInstanceWarning(instanceSubject(key))
	}
	for session := range r.pinnedRequests {
		if session.VRF != api.DefaultVRF {
			return
		}
	}
	r.clearFailedLook()
}

// hasClosedSession reports whether a pinned session of key is not open.
func (r *runtimeState) hasClosedSession(key loopKey) bool {
	for session := range r.pinnedRequests {
		if (loopKey{vrf: session.VRF, mode: session.Mode}) != key {
			continue
		}
		if _, open := r.pinned[session]; open {
			continue
		}
		return true
	}
	return false
}

// failedLook is one run of looks that fail for one cause.
type failedLook struct {
	cause  string
	raises issuequeue.RunRaises
}

// reportFailedLook logs and raises that a look could not open the loops it had to. The worker
// tries again up to every minute, so one cause is logged and raised once: only a raise that the
// daemon refused is repeated. The warning stands until clearFailedLook. The caller MUST hold
// runtimeStateGuard.
func (r *runtimeState) reportFailedLook(cause error, now time.Time) {
	text := cause.Error()
	reported := r.failedLook != nil && r.failedLook.cause == text
	if !reported {
		r.failedLook = &failedLook{cause: text}
		raiseErr := r.raiseFailedLook(now)
		logger().Warn("bfd could not open the sessions of a network instance on its new VRF device",
			"code", instanceLoopCode, "err", cause,
			"effect", "the BFD sessions of that instance are down; ze tries again, at least every minute",
			"fix", instanceFix, issuequeue.Outcome(raiseErr))
		return
	}
	if !r.failedLook.raises.RetryDue(now, reopenRetryMax) {
		return
	}
	if err := r.raiseFailedLook(now); err != nil {
		reportRefused(instanceLoopCode, lookSubject)(err)
	}
}

// raiseFailedLook raises the warning of r.failedLook, which MUST NOT be nil.
func (r *runtimeState) raiseFailedLook(now time.Time) error {
	refused := r.failedLook.raises.Offer(now)
	if r.issues == nil {
		refused(errNoReportQueue)
		return errNoReportQueue
	}
	err := r.issues.RaiseWarning(instanceLoopCode, lookSubject,
		report.FitMessage("BFD could not open the sessions of a network instance on its new VRF device, and tries again: "+r.failedLook.cause),
		instanceFix, func(err error) {
			refused(err)
			reportRefused(instanceLoopCode, lookSubject)(err)
		})
	if err != nil {
		refused(err)
	}
	return err
}

// clearFailedLook clears the warning of reportFailedLook. The caller MUST hold runtimeStateGuard.
func (r *runtimeState) clearFailedLook() {
	if r.failedLook != nil {
		r.failedLook = nil
		r.clearInstanceWarning(lookSubject)
	}
}

func (r *runtimeState) clearInstanceWarning(subject string) {
	if r.issues == nil {
		return
	}
	if err := r.issues.ClearWarning(instanceLoopCode, subject, reportRefused(instanceLoopCode, subject)); err != nil {
		reportRefused(instanceLoopCode, subject)(err)
	}
}

// raiseUnreadCreatedEvent raises that the payload of an interface "created" event could not be
// read. The interface component writes it, so that is a defect of Ze.
func (r *runtimeState) raiseUnreadCreatedEvent(cause error) error {
	return r.raiseInstanceEvent(diagnostic.CodeDoctorInternalDefect, "bfd interface created event",
		"BFD cannot read an interface created event, so it compares every VRF device: "+cause.Error(), "ze show errors")
}
