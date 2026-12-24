// Design: docs/architecture/bfd.md -- the problems of the loops that are bound to a device
// Related: reopen.go -- the Warn lines these reports go with
// Related: register.go -- bfdDiagnosticCodes, which describes the codes

package bfd

import (
	"errors"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/transport"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	// instanceFix shows whether the device of a loop exists: a VRF device or an interface.
	instanceFix = "ze show interface"
	// lookSubject is the subject of a look that failed: it is about every bound loop.
	lookSubject = "network instances"
)

// errNoReportQueue answers a raise before runBFDPlugin started the report queue. Only a test
// that builds the state alone meets it.
var errNoReportQueue = errors.New("bfd: no report queue is started")

// reportingTransport is a transport that raises error events of its own.
type reportingTransport interface {
	SetIssueReporter(r transport.IssueReporter)
}

// loopSubject names the loop of key on the report bus.
func loopSubject(key loopKey) string {
	return "network instance " + key.vrf + " " + key.mode.String()
}

// reportRefused answers the callback of a report under code that the daemon did not take.
// The line has the code of the loops of an instance, and names the lost report beside it.
func reportRefused(code, subject string) func(error) {
	return func(err error) {
		logger().Warn("bfd: the daemon did not take a report about a network instance",
			"code", instanceLoopCode, "report", code, "subject", subject, "err", err, "fix", "ze show warnings")
	}
}

// raiseLoopEvent raises something that happened once to a bound loop.
func (r *runtimeState) raiseLoopEvent(code, subject, message, fix string) error {
	if r.issues == nil {
		return errNoReportQueue
	}
	return r.issues.RaiseError(code, subject, report.FitMessage(message), fix, reportRefused(code, subject))
}

// settleWaitingLoops makes the warnings about absent devices agree with the loops. A loop
// whose device does not exist has the warning while a client holds a session of it, one of
// the config or one of a protocol. The warning of a failed look ends with the last such client.
// Each change of a session or of the sockets of a loop calls it. The caller MUST hold
// runtimeStateGuard.
func (r *runtimeState) settleWaitingLoops() {
	for _, key := range r.boundLoopKeys() {
		if r.waitingLoops[key] {
			continue
		}
		if r.waitsForDevice(key) {
			r.reportWaitingLoop(key)
		}
	}
	for key := range r.waitingLoops {
		if r.waitsForDevice(key) {
			continue
		}
		delete(r.waitingLoops, key)
		r.clearLoopWarning(loopSubject(key))
	}
	if !r.hasBoundClient() {
		r.clearFailedLook()
	}
}

// waitsForDevice reports whether a client holds a session of key, a loop that is bound to a
// device, while that device does not exist.
func (r *runtimeState) waitsForDevice(key loopKey) bool {
	loop, runs := r.loops[key]
	if !runs {
		return false
	}
	index, known := r.loopIndexes[key]
	return known && index == 0 && loop.HasClients()
}

// hasBoundClient reports whether a client holds a session of a loop that is bound to a device.
func (r *runtimeState) hasBoundClient() bool {
	return slices.ContainsFunc(r.boundLoopKeys(), func(key loopKey) bool { return r.loops[key].HasClients() })
}

// reportWaitingLoop raises and logs that the device of key does not exist. It names the
// device, because only a VRF device has the name of its instance. The warning stands until
// settleWaitingLoops clears it.
func (r *runtimeState) reportWaitingLoop(key loopKey) {
	r.waitingLoops[key] = true
	effect := "the " + key.mode.String() + " BFD sessions of network instance " + key.vrf + " are down until " + r.deviceName(key) + " exists"
	raiseErr := errNoReportQueue
	if r.issues != nil {
		subject := loopSubject(key)
		raiseErr = r.issues.RaiseWarning(instanceLoopCode, subject,
			report.FitMessage(effect+": "+errNoLoopDevice.Error()),
			instanceFix, reportRefused(instanceLoopCode, subject))
	}
	logger().Warn("bfd sessions wait for the device their sockets are bound to",
		"code", instanceLoopCode, "mode", key.mode.String(), keyNetworkInstance, key.vrf, "err", errNoLoopDevice,
		"effect", effect,
		"fix", instanceFix, issuequeue.Outcome(raiseErr))
}

// failedLook is one run of looks that fail for one cause.
type failedLook struct {
	cause  string
	raises issuequeue.RunRaises
}

// reportFailedLook logs and raises that a look could not open the sockets it had to. The follower
// tries again up to every minute, so one cause is logged and raised once: only a raise that the
// daemon refused is repeated. The warning stands until clearFailedLook. The caller MUST hold
// runtimeStateGuard.
func (r *runtimeState) reportFailedLook(cause error, now time.Time) {
	text := cause.Error()
	reported := r.failedLook != nil && r.failedLook.cause == text
	if !reported {
		r.failedLook = &failedLook{cause: text}
		raiseErr := r.raiseFailedLook(now)
		logger().Warn("bfd could not open the sockets of a network instance on their device",
			"code", instanceLoopCode, "err", cause,
			"effect", "the BFD sessions on those sockets are down; ze tries again, at least every minute",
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
		report.FitMessage("BFD could not open the sockets of a network instance on their device, and tries again: "+r.failedLook.cause),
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
		r.clearLoopWarning(lookSubject)
	}
}

func (r *runtimeState) clearLoopWarning(subject string) {
	if r.issues == nil {
		return
	}
	if err := r.issues.ClearWarning(instanceLoopCode, subject, reportRefused(instanceLoopCode, subject)); err != nil {
		reportRefused(instanceLoopCode, subject)(err)
	}
}

// raiseUnreadLinkEvent raises that the payload of an interface event could not be read. The
// interface component writes it, so that is a defect of Ze.
func (r *runtimeState) raiseUnreadLinkEvent(cause error) error {
	return r.raiseLoopEvent(diagnostic.CodeDoctorInternalDefect, "bfd interface event",
		"BFD cannot read an interface event, so it compares the device of every loop: "+cause.Error(), showErrorsCommand)
}
