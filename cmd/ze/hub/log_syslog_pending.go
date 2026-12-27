// Design: docs/guide/logging.md -- doctor-log-syslog-pending report bus and runtime check
// Related: register_log_syslog_doctor.go -- doctor code, event code, and hook registration
// Related: internal/core/slogutil/syslog.go -- PendingSyslogTargets, SetSyslogPendingHook

package hub

import (
	"sync"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	syslogPendingReportSource = "system.log.syslog"
	defaultDNSServerFix       = "set system name-server 192.0.2.53 source-address auto"
)

type syslogPendingKey struct {
	instance string
	target   string
}

var (
	syslogPendingReportMu      sync.Mutex
	syslogPendingActiveTargets = make(map[syslogPendingKey]struct{})
)

// syncSyslogPendingReports reconciles the report bus against the live set of
// pending syslog collectors reported by slogutil. Safe for concurrent use.
// MUST NOT emit slogutil log records synchronously (runs inside dispatcher hooks).
func syncSyslogPendingReports(statuses []slogutil.SyslogTargetPendingStatus) {
	current := make(map[syslogPendingKey]slogutil.SyslogTargetPendingStatus, len(statuses))
	for _, st := range statuses {
		key := syslogPendingKey{
			instance: slogutil.NormalizeSyslogNetworkInstance(st.NetworkInstance),
			target:   st.Target,
		}
		current[key] = st
	}

	syslogPendingReportMu.Lock()
	var toClear []syslogPendingKey
	for key := range syslogPendingActiveTargets {
		if _, stillPending := current[key]; !stillPending {
			toClear = append(toClear, key)
			delete(syslogPendingActiveTargets, key)
		}
	}
	for key := range current {
		syslogPendingActiveTargets[key] = struct{}{}
	}
	syslogPendingReportMu.Unlock()

	for _, key := range toClear {
		report.ClearWarningInInstance(key.instance, syslogPendingReportSource, codeDoctorLogSyslogPending, key.target)
	}
	for _, st := range statuses {
		instance := slogutil.NormalizeSyslogNetworkInstance(st.NetworkInstance)
		msg, fix := formatSyslogPendingDiagnostic(st)
		stateName := "connection"
		switch st.State {
		case slogutil.SyslogPendingDNS:
			stateName = "dns"
		case slogutil.SyslogPendingDevice:
			stateName = "device"
		case slogutil.SyslogPendingConnect, slogutil.SyslogPendingUnspecified:
		}
		detail := map[string]any{
			"host":          st.Host,
			"target":        st.Target,
			"waiting-for":   stateName,
			"pending-count": st.PendingCount,
			"dropped-count": st.DroppedCount,
		}
		if instance != "" {
			detail["network-instance"] = instance
		}
		report.RaiseWarningFixInInstance(instance, syslogPendingReportSource, codeDoctorLogSyslogPending, st.Target, msg, fix, detail)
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
	case slogutil.SyslogPendingDevice:
		instance := slogutil.NormalizeSyslogNetworkInstance(st.NetworkInstance)
		if instance == "" {
			instance = networkinstance.DefaultName
		}
		tb.Str(" is awaiting network-instance ").Str(instance).Str(" device")
	case slogutil.SyslogPendingUnspecified:
		tb.Str(" is pending delivery")
	}
	tb.Str(" (").Int(int64(st.PendingCount)).Str(" buffered entries")
	if st.DroppedCount > 0 {
		tb.Str(", ").Uint(st.DroppedCount).Str(" dropped")
	}
	tb.Byte(')')
	msg = tb.String()

	if st.State == slogutil.SyslogPendingDevice {
		if st.Fix != "" {
			return msg, st.Fix
		}
		return msg, networkinstance.MissingDeviceFix()
	}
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
