// Design: docs/architecture/doctor-and-health-checks.md -- events of a pushed configuration file.
// Related: doctor_codes.go -- the description of both codes.
// Related: ../pushed_inbox_report.go -- reportPushed raises the events this registers.

package hub

import "github.com/ze-software/ze/internal/core/diagnostic"

func init() {
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorConfigPushNotApplied}); err != nil {
		panic("BUG: hub: pushed configuration event registration refused: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorConfigPushNotCleared}); err != nil {
		panic("BUG: hub: pushed configuration event registration refused: " + err.Error())
	}
}
