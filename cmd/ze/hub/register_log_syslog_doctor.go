// Design: docs/guide/logging.md -- runtime doctor checks for syslog pending and restart findings
// Related: log_syslog_pending.go -- checkLogSyslogPending, syncSyslogPendingReports
// Related: log_restart_report.go -- checkLogSyslogRestart
// Related: doctor_codes.go -- codeDoctorLogSyslogPending, codeDoctorLogSyslogRestart

package hub

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	logSyslogPendingOrder = 2860
	logSyslogRestartOrder = 2865
)

func init() {
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{
		Code: codeDoctorLogSyslogPending,
	}); err != nil {
		panic("BUG: hub: log-syslog-pending event code registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "log-syslog-pending",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        logSyslogPendingOrder,
		Component:    "logging",
		Dependencies: []string{depServiceConfiguration},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorLogSyslogPending},
		Check:        checkLogSyslogPending,
	}); err != nil {
		panic("BUG: hub: log-syslog-pending doctor registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(diagnostic.DoctorCheck{
		Name:         "log-syslog-restart",
		Phase:        diagnostic.DoctorPhaseRuntime,
		Order:        logSyslogRestartOrder,
		Component:    "logging",
		Dependencies: []string{depServiceConfiguration},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeDoctorLogSyslogRestart},
		Check:        checkLogSyslogRestart,
	}); err != nil {
		panic("BUG: hub: log-syslog-restart doctor registration refused: " + err.Error())
	}
	slogutil.SetSyslogPendingHook(syncSyslogPendingReports)
}
