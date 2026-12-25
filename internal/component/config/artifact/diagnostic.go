// Design: docs/architecture/doctor-and-health-checks.md -- private backup storage failures.
package artifact

import (
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/slogutil"
)

var artifactLog = slogutil.LoggerWithDesc("config.artifact", "Configuration backup artifact persistence")

func init() {
	registerDoctorCodes()
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorBackupWorkspaceStorage}); err != nil {
		panic("BUG: backup workspace event registration refused: " + err.Error())
	}
}

// ReportStorageFailure keeps this class visible in the existing runtime
// doctor recent-events check without retaining uploaded content or filenames.
// One fixed source and subject bound events across every workspace and owner.
func ReportStorageFailure() {
	const fix = "Run ze show doctor, check free space and backup-folder permissions, then retry /backups/"
	const message = "A private backup workspace storage operation did not finish. Live configuration was not changed."
	report.RaiseErrorFixOnce("backup-workspace", CodeDoctorBackupWorkspaceStorage, "private-artifact",
		message, fix, time.Minute)
	artifactLog.Warn(message, "code", CodeDoctorBackupWorkspaceStorage, "fix", fix)
}
