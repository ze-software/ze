//go:build ze_ssh

// Design: docs/architecture/doctor-and-health-checks.md -- monitor session failures the session cannot show.
// Related: ssh_monitor_session.go -- the session worker whose failures this raises.
package hub

import (
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

const (
	monitorSessionEventSource  = "ssh-server"
	monitorSessionEventSubject = "monitor-session"
	monitorSessionEventWindow  = time.Minute
	monitorSessionFailedReport = "An interactive monitor session failed after its operator could no longer see it: " +
		"its | save files were not written or not cleaned up, or its error was not shown. " +
		"The hub.ssh log line names the user and the error."
)

func init() {
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorMonitorSessionFailed}); err != nil {
		panic("BUG: hub: monitor session event registration refused: " + err.Error())
	}
}

// raiseMonitorSessionFailed raises codeDoctorMonitorSessionFailed on the
// report bus at most once per minute across sessions. The event carries
// neither the username nor the error value: the caller's log line carries
// both, and the fix names the command that shows it. Safe for concurrent use.
func raiseMonitorSessionFailed() {
	report.RaiseErrorFixOnce(monitorSessionEventSource, codeDoctorMonitorSessionFailed, monitorSessionEventSubject,
		monitorSessionFailedReport, monitorSessionFailedFix, monitorSessionEventWindow)
}
