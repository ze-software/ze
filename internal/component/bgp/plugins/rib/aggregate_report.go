// Design: docs/architecture/doctor-and-health-checks.md -- the warning that a configured aggregate is not created
// Related: aggregate.go -- noteAggregateReason and recomputeAllAggregates keep aggregateReasons and wake the worker
// Related: rib_source_shutdown.go -- startRIBWorkers runs the worker
// Related: doctor_runtime.go -- ribDoctorDeclarations declares the check

package rib

import (
	"context"
	"maps"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const aggregateSuppressedDoctorName = "bgp-rib-aggregate-suppressed"

func aggregateSuppressedDoctorDeclaration() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  aggregateSuppressedDoctorName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeDoctorBGPAggregateSuppressed},
	}
}

// aggregateReasonsSnapshot copies the reason of each aggregate that is not formed.
func (r *RIBManager) aggregateReasonsSnapshot() map[netip.Prefix]string {
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	return maps.Clone(r.aggregateReasons)
}

func sortedAggregatePrefixes(reasons map[netip.Prefix]string) []netip.Prefix {
	return slices.SortedFunc(maps.Keys(reasons), netip.Prefix.Compare)
}

func aggregateSuppressedMessage(prefix netip.Prefix, reason string) string {
	var tb textbuf.Buffer
	tb.Str("Ze does not create the BGP aggregate ").Str(prefix.String()).Str(": ").Str(reason).
		Str(". No peer is sent a route for it, and this router installs no discard route for it.")
	return fitReportText(tb.String(), rpc.ReportMessageMax)
}

func aggregateReportSubject(prefix netip.Prefix) string {
	return "bgp aggregate " + prefix.String()
}

// aggregateSuppressedDoctorCheck reports each configured aggregate that is not
// formed, in prefix order.
func (r *RIBManager) aggregateSuppressedDoctorCheck() []rpc.DoctorCheckDiagnostic {
	reasons := r.aggregateReasonsSnapshot()
	if len(reasons) == 0 {
		return nil
	}
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(reasons))
	for _, prefix := range sortedAggregatePrefixes(reasons) {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPAggregateSuppressed,
			Severity: doctorSeverityWarning,
			Message:  aggregateSuppressedMessage(prefix, reasons[prefix]),
			Fix:      fixShowBGPRIB,
		})
	}
	return findings
}

// wakeAggregateReportsLocked tells the worker that aggregateReasons changed. It
// never blocks: a wake already waiting covers this change too.
// Caller MUST hold aggregateMu.
func (r *RIBManager) wakeAggregateReportsLocked() {
	select {
	case r.aggregateReportWake <- struct{}{}:
	default:
	}
}

// runAggregateReports keeps one active warning on the report bus for each
// aggregate that is not formed. An election finds the reason while it holds
// locks, so it only wakes this worker, which reports with none held.
func (r *RIBManager) runAggregateReports(ctx context.Context) {
	if r.plugin == nil {
		return
	}
	// The first pass below reads what was recorded before the channel existed.
	wake := make(chan struct{}, 1)
	r.aggregateMu.Lock()
	r.aggregateReportWake = wake
	r.aggregateMu.Unlock()

	reporter := newAggregateReporter(r)
	timer := time.NewTimer(rpc.ReportRaiseWindow)
	defer timer.Stop()
	for {
		var retry <-chan time.Time
		if reporter.settle(ctx, time.Now()) {
			timer.Reset(rpc.ReportRaiseWindow)
			retry = timer.C
		}
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-retry:
		}
	}
}

// aggregateReporter is what the engine acknowledged. One goroutine owns it.
type aggregateReporter struct {
	manager *RIBManager
	// reported holds the reason of each warning that is active on the bus.
	reported map[netip.Prefix]string
	// notBefore delays a prefix whose last report was refused, so elections
	// that keep waking the worker do not repeat the request.
	notBefore map[netip.Prefix]time.Time
}

func newAggregateReporter(r *RIBManager) *aggregateReporter {
	return &aggregateReporter{
		manager:   r,
		reported:  make(map[netip.Prefix]string),
		notBefore: make(map[netip.Prefix]time.Time),
	}
}

// settle raises a warning for each new or changed reason and clears the warning
// of each reason that is gone. It answers whether a report is still owed.
// Caller MUST NOT hold aggregateMu or peerMu.
func (a *aggregateReporter) settle(ctx context.Context, now time.Time) bool {
	reasons := a.manager.aggregateReasonsSnapshot()
	owed := false
	for _, prefix := range sortedAggregatePrefixes(reasons) {
		reason := reasons[prefix]
		if a.reported[prefix] == reason {
			continue
		}
		if !a.report(ctx, now, prefix, func(work context.Context) error {
			return a.manager.plugin.RaiseIssue(work, sdk.Issue{
				NetworkInstance: a.manager.networkInstance,
				Severity:        rpc.ReportWarning, Code: codeDoctorBGPAggregateSuppressed,
				Subject: aggregateReportSubject(prefix), Message: aggregateSuppressedMessage(prefix, reason),
				Fix: fixShowBGPRIB,
			})
		}) {
			owed = true
			continue
		}
		a.reported[prefix] = reason
	}
	for _, prefix := range sortedAggregatePrefixes(a.reported) {
		if _, active := reasons[prefix]; active {
			continue
		}
		if !a.report(ctx, now, prefix, func(work context.Context) error {
			return a.manager.plugin.ClearIssueInInstance(work, a.manager.networkInstance, codeDoctorBGPAggregateSuppressed, aggregateReportSubject(prefix))
		}) {
			owed = true
			continue
		}
		delete(a.reported, prefix)
	}
	for prefix := range a.notBefore {
		_, active := reasons[prefix]
		_, reported := a.reported[prefix]
		if !active && !reported {
			delete(a.notBefore, prefix) // Never raised, and nothing is owed.
		}
	}
	return owed
}

// report sends one request, unless an earlier refusal still delays the prefix,
// and answers whether the engine accepted it.
func (a *aggregateReporter) report(ctx context.Context, now time.Time, prefix netip.Prefix, send func(context.Context) error) bool {
	if now.Before(a.notBefore[prefix]) {
		return false
	}
	work, cancel := context.WithTimeout(ctx, advertiseReportBudget)
	defer cancel()
	if err := send(work); err != nil {
		if ctx.Err() != nil {
			return false // The plugin is stopping.
		}
		a.notBefore[prefix] = now.Add(rpc.ReportRaiseWindow)
		logger().Warn("bgp-rib: aggregate warning not accepted by the report bus, retrying",
			"code", codeDoctorBGPAggregateSuppressed,
			"prefix", prefix,
			"error", err,
			"fix", fixShowErrors)
		return false
	}
	delete(a.notBefore, prefix)
	return true
}
