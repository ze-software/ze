// Design: docs/architecture/doctor-and-health-checks.md -- recent events: an L2TP subscriber refused a delegated IPv6 prefix
// Related: handler_registry.go -- BindPrefixDelegation reports each refused allocation through prefixRefusalLimiter
// Related: register_admission_diagnostic.go -- the other L2TP refusal event, registered the same way
package l2tp

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	codeL2TPPrefixNotDelegated = "doctor-l2tp-prefix-not-delegated"
	prefixNotDelegatedWhy      = "The subscriber's router gets no IPv6 prefix, so the networks behind it have no IPv6 until the pool gives one. " +
		"Configure a pool with set l2tp pool ipv6-pd block <prefix>, or widen the block when the pool is exhausted"
	prefixNotDelegatedFix = "ze show l2tp pool"
	// prefixRefusalWindow bounds the WARN line and the report-bus event of one
	// subscriber to one per window. A router that gets NoPrefixAvail sends
	// its Solicit again every few seconds, and the error ring is shared with
	// every other producer in the daemon.
	prefixRefusalWindow = time.Minute
)

func init() {
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code: codeL2TPPrefixNotDelegated, Title: "L2TP subscriber got no delegated IPv6 prefix",
		Description: prefixNotDelegatedWhy + ". Ze answers each DHCPv6 Solicit of the subscriber with NoPrefixAvail. " +
			"The event names the subscriber and the reason: no prefix pool is configured, the pool is exhausted, or the prefix RADIUS assigned could not be reserved. " +
			"A subscriber that RADIUS sends to a named pool (Framed-IPv6-Pool) takes its prefix from l2tp pool named-ipv6-pool <name> block. " +
			"The refusals of one subscriber are reported at most once a minute, with the count of the refusals since the last report.",
		Examples: []string{prefixNotDelegatedFix, "set l2tp pool ipv6-pd block <prefix>", "ze show diagnostic " + codeL2TPPrefixNotDelegated},
	}); err != nil {
		panic("BUG: L2TP prefix-delegation diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeL2TPPrefixNotDelegated}); err != nil {
		panic("BUG: L2TP prefix-delegation event registration failed: " + err.Error())
	}
}

// prefixRefusalLimiter reports the refused prefix allocations of one bound
// session, so of one subscriber ID, at most once per prefixRefusalWindow. It
// lives in the session's binding and goes away with it, so it holds no map
// and needs no bound of its own. The zero value is ready to use.
//
// Concurrency: safe for concurrent use. mu is a leaf mutex: report raises on
// the report bus after it is released.
type prefixRefusalLimiter struct {
	mu         sync.Mutex
	reported   bool // a report was written, so lastReport holds its time
	lastReport time.Time
	unreported uint64
}

// note records one refusal at now. It answers whether the refusal is reported
// now and, when it is, how many refusals went unreported since the previous
// report.
func (l *prefixRefusalLimiter) note(now time.Time) (unreported uint64, due bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.reported {
		if now.Sub(l.lastReport) < prefixRefusalWindow {
			l.unreported++
			return l.unreported, false
		}
	}
	unreported = l.unreported
	l.reported, l.lastReport, l.unreported = true, now, 0
	return unreported, true
}

// report tells the operator that the pool refused req's subscriber a
// delegated prefix for reason: a WARN line and an error event on the report
// bus, both under codeL2TPPrefixNotDelegated and naming the subscriber, at
// most once per prefixRefusalWindow. Safe for concurrent use; takes no l2tp
// lock.
func (l *prefixRefusalLimiter) report(logger *slog.Logger, req PrefixRequest, reason string, now time.Time) {
	unreported, due := l.note(now)
	if !due {
		return
	}
	var problem textbuf.Buffer
	problem.Str("l2tp: no IPv6 prefix delegated to subscriber ").Str(req.SubscriberID).Str(": ").Str(reason)
	if unreported > 0 {
		problem.Str(" (").Uint(unreported).Str(" more refusals since the last report)")
	}
	failure := opererr.New(problem.String(), prefixNotDelegatedWhy, prefixNotDelegatedFix)
	logger.LogAttrs(context.Background(), slog.LevelWarn, failure.Problem(),
		failure.LogAttrs(slog.String("code", codeL2TPPrefixNotDelegated),
			slog.String(reportFieldSubscriberID, req.SubscriberID),
			slog.Uint64(reportFieldTunnelID, uint64(req.TunnelID)),
			slog.Uint64(reportFieldSessionID, uint64(req.SessionID)),
			slog.String("reason", reason))...)
	report.RaiseErrorFix(SubsystemName, codeL2TPPrefixNotDelegated, req.SubscriberID,
		report.FitMessage(failure.Problem()+". "+failure.Why()), failure.Fix(),
		map[string]any{
			reportFieldSubscriberID: req.SubscriberID, reportFieldTunnelID: req.TunnelID,
			reportFieldSessionID: req.SessionID, "reason": reason,
		})
}
