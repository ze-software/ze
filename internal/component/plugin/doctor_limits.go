// Design: docs/architecture/doctor-and-health-checks.md -- the limits of the doctor checks of running plugins

package plugin

import "time"

// The limits of the doctor checks of the running plugins. They live here because
// three packages wait for the same checks: the plugin server runs them, show doctor
// passes the limits, and the local ze doctor waits for the whole answer. A caller
// that bounds its own wait MUST wait longer than DoctorPluginsTimeout.
const (
	// DoctorQueueWait bounds how long the checks of one plugin wait for its worker,
	// which can still run the checks of an earlier show doctor.
	DoctorQueueWait = 5 * time.Second

	// DoctorCheckTimeout bounds one check of one plugin.
	DoctorCheckTimeout = 5 * time.Second

	// DoctorBatchChecks is how many full check limits all the checks of one plugin
	// have together. It is two, so that one slow check leaves the others the time
	// of a whole check.
	DoctorBatchChecks = 2

	// DoctorBatchTimeout bounds all the checks of one plugin in one show doctor.
	DoctorBatchTimeout = DoctorBatchChecks * DoctorCheckTimeout

	// DoctorPluginsTimeout bounds the checks of all the plugins in one show doctor.
	// The plugins are asked at the same time, so it does not grow with their number.
	DoctorPluginsTimeout = DoctorQueueWait + DoctorBatchTimeout
)
