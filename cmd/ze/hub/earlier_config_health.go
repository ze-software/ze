// Design: docs/architecture/hub-architecture.md -- starting from an earlier accepted configuration.
// Related: rescue_report.go -- buildRescueReport, the text of a refused start
// Related: local_ca.go -- recoverBootConfig, which records a downgrade recovery
// Related: main_reload.go -- endEarlierConfiguration, which ends both states
// Related: register_config_rescue.go -- the doctor check and the health row

package hub

import (
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// downgradeRecovery is the path of the configuration that this start replaced
// with a saved one, because a newer Ze wrote it and this Ze could not load it.
// Nil in every other start. Safe for concurrent use.
var downgradeRecovery atomic.Pointer[string]

func recordDowngradeRecovery(configPath string) {
	downgradeRecovery.Store(&configPath)
}

func clearDowngradeRecovery() {
	downgradeRecovery.Store(nil)
}

// earlierConfigFindings answers why this daemon runs an earlier configuration,
// and nothing when it runs the one it was started with. `ze doctor` and
// `show health` both read it, so they cannot disagree.
func earlierConfigFindings() []diagnostic.Diagnostic {
	if state := activeRescue.Load(); state != nil {
		report := buildRescueReport(state)
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorConfigRescue,
			Severity: diagnostic.SeverityError,
			Message:  report.DoctorMessage,
			Fix:      report.DoctorFix,
		}}
	}
	if path := downgradeRecovery.Load(); path != nil {
		var message, fix textbuf.Buffer
		message.Str("Ze runs an earlier configuration, because a newer Ze release wrote ").Str(*path).
			Str(" and this release could not load it. The replaced text is in the configuration history.")
		fix.Str("find the replaced text with: ze config history ").Str(*path).
			Str(" (it is the newest revision that the newer release wrote), then commit the settings that this release supports, or install the newer release and roll back to that text")
		return []diagnostic.Diagnostic{{
			Code:     codeDoctorConfigDowngraded,
			Severity: diagnostic.SeverityWarning,
			Message:  message.String(),
			Fix:      fix.String(),
		}}
	}
	return nil
}

// runsEarlierConfig is the gate of the configuration health row.
func runsEarlierConfig() bool {
	if activeRescue.Load() != nil {
		return true
	}
	return downgradeRecovery.Load() != nil
}

// checkEarlierConfigHealth reports degraded, with the message of `ze doctor`,
// while Ze runs an earlier configuration. A service that only the replaced
// configuration holds has no row of its own.
func checkEarlierConfigHealth() (health.Status, string) {
	findings := earlierConfigFindings()
	if len(findings) == 0 {
		// A reload was accepted after the gate answered.
		return health.StatusHealthy, ""
	}
	var reason textbuf.Buffer
	reason.Str(findings[0].Message).Str(earlierConfigRowFix)
	return health.StatusDegraded, reason.String()
}

// earlierConfigRowFix ends the row. The finding holds the fix, and only the
// running daemon has the finding.
const earlierConfigRowFix = " Run `" + showDoctorCommand + "` for the fix."
