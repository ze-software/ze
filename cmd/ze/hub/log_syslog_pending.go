// Design: docs/guide/logging.md -- doctor-log-syslog-pending report bus and runtime check
// Related: register_log_syslog_doctor.go -- doctor code, event code, and hook registration
// Related: internal/core/slogutil/syslog.go -- PendingSyslogTargets, SetSyslogPendingHook

package hub

import (
	"sync"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	syslogPendingReportSource = "system.log.syslog"
	defaultDNSServerFix       = "set system name-server 192.0.2.53 source-address auto"
)

var (
	syslogPendingReportMu      sync.Mutex
	syslogPendingActiveTargets = make(map[string]struct{})
)

// syncSyslogPendingReports reconciles the report bus against the live set of
// pending syslog collectors reported by slogutil. Safe for concurrent use.
// MUST NOT emit slogutil log records synchronously (runs inside dispatcher hooks).
func syncSyslogPendingReports(statuses []slogutil.SyslogTargetPendingStatus) {
	current := make(map[string]slogutil.SyslogTargetPendingStatus, len(statuses))
	for _, st := range statuses {
		current[st.Target] = st
	}

	syslogPendingReportMu.Lock()
	var toClear []string
	for target := range syslogPendingActiveTargets {
		if _, stillPending := current[target]; !stillPending {
			toClear = append(toClear, target)
			delete(syslogPendingActiveTargets, target)
		}
	}
	for target := range current {
		syslogPendingActiveTargets[target] = struct{}{}
	}
	syslogPendingReportMu.Unlock()

	for _, target := range toClear {
		report.ClearWarning(syslogPendingReportSource, codeDoctorLogSyslogPending, target)
	}
	for _, st := range statuses {
		msg, fix := formatSyslogPendingDiagnostic(st)
		stateName := "connection"
		if st.State == slogutil.SyslogPendingDNS {
			stateName = "dns"
		}
		report.RaiseWarningFix(syslogPendingReportSource, codeDoctorLogSyslogPending, st.Target, msg, fix, map[string]any{
			"host":          st.Host,
			"target":        st.Target,
			"waiting-for":   stateName,
			"pending-count": st.PendingCount,
			"dropped-count": st.DroppedCount,
		})
	}
}

// checkLogSyslogPending is the runtime doctor check surfacing every syslog
// collector awaiting DNS resolution or connection alongside its buffered count.
func checkLogSyslogPending(_ diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	statuses := slogutil.PendingSyslogTargets()
	if len(statuses) == 0 {
		return nil
	}
	diags := make([]diagnostic.Diagnostic, 0, len(statuses))
	for _, st := range statuses {
		msg, fix := formatSyslogPendingDiagnostic(st)
		diags = append(diags, diagnostic.Diagnostic{
			Severity: diagnostic.SeverityWarning,
			Code:     codeDoctorLogSyslogPending,
			Message:  msg,
			Fix:      fix,
		})
	}
	return diags
}

func formatSyslogPendingDiagnostic(st slogutil.SyslogTargetPendingStatus) (msg, fix string) {
	var tb textbuf.Buffer
	tb.Str("system log syslog host ").Str(st.Target)
	switch st.State {
	case slogutil.SyslogPendingDNS:
		tb.Str(" is awaiting DNS resolution")
	case slogutil.SyslogPendingConnect:
		tb.Str(" is awaiting connection")
	case slogutil.SyslogPendingUnspecified:
		tb.Str(" is pending delivery")
	}
	tb.Str(" (").Int(int64(st.PendingCount)).Str(" buffered entries")
	if st.DroppedCount > 0 {
		tb.Str(", ").Uint(st.DroppedCount).Str(" dropped")
	}
	tb.Byte(')')
	msg = tb.String()

	if st.State == slogutil.SyslogPendingDNS && st.NoDNSServer {
		if st.Fix != "" {
			return msg, st.Fix
		}
		return msg, defaultDNSServerFix
	}
	host := st.Host
	if host == "" {
		host = st.Target
	}
	return msg, "ze show log recent | limit state pending | limit host " + host
}
