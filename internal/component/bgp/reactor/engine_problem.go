// Design: docs/architecture/doctor-and-health-checks.md -- the BGP reactor's transient incidents.
package reactor

import (
	"time"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
)

// reportEngineDefect keeps one incident per internal failure site in a minute.
// Both arguments describe the failed operation and come from Ze.
func reportEngineDefect(subject, message string) {
	report.RaiseErrorFixOnce(reportSourceBGP, diagnostic.CodeDoctorInternalDefect, subject, message, exampleShowErrors, time.Minute)
}

// reportPluginRequestRefusal identifies the caller from its authenticated
// sender. A second invalid route request from that caller shares the incident.
func reportPluginRequestRefusal(sender plugin.Sender, message string) {
	report.RaiseErrorFixOnce(reportSourceBGP, diagnostic.CodeDoctorPluginRequestRefused,
		fitSendRefusalSubject(sender.String()), message, showSubsystemListCommand, time.Minute)
}
