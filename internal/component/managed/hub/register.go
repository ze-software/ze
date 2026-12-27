// Design: docs/architecture/fleet-config.md -- startup registration of managed hub doctor codes, event codes, and report receivers.
// Related: doctor_codes.go -- registerManagedDoctorCodes and CodeDoctorManaged* constants.
// Related: fleet_report.go -- registerManagedReportReceivers.

package hub

import (
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// managedEventCodes are the report-bus codes the managed hub raises as events,
// which the recent-events doctor check reports (see
// docs/architecture/doctor-and-health-checks.md, "Event codes"): a managed
// client never told of a change, a managed client whose config-fetch answer
// could not be sent over a live connection, a managed configuration hash
// chain that did not converge after resync, and a stored device configuration
// that cannot be read.
var managedEventCodes = []diagnostic.EventCode{
	{Code: CodeDoctorManagedClientNotifyDropped},
	{Code: CodeDoctorManagedConfigFetchUndelivered},
	{Code: CodeDoctorManagedChainDrift},
	{Code: CodeDoctorManagedDeviceConfigUnreadable},
}

func init() {
	registerManagedDoctorCodes()
	registerManagedReportReceivers()
	for _, event := range managedEventCodes {
		if err := diagnostic.RegisterEventCode(event); err != nil {
			panic("BUG: managed/hub: event code registration refused: " + err.Error())
		}
	}
}
