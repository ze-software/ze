// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by host-cmd.
// Related: storage_grown_doctor.go -- storage-grown doctor check implementation

package cmd

import "github.com/ze-software/ze/internal/core/diagnostic"

const codeDoctorStorageNotGrown = "doctor-storage-not-grown"

var storageNotGrownCodeMeta = diagnostic.CodeMeta{
	Code:        codeDoctorStorageNotGrown,
	Title:       "Persistent storage is smaller than its disk",
	Description: "On an appliance, the persistent partition or its filesystem does not reach the end of the disk, so the rest of the disk is not used. The installer grows both when it installs a system. A system that was written to its disk another way, or whose growth failed at install, keeps the size of the image. Run request system storage grow to grow the storage with no reboot, and show host | storage to read the sizes. The same code is reported as a warning when the sizes cannot be read, because the storage may then be smaller than its disk.",
	Examples:    []string{"ze doctor '|' json", "ze request system storage grow", "ze show host | storage"},
}

func init() {
	if err := diagnostic.Register(storageNotGrownCodeMeta); err != nil {
		panic("BUG: host-cmd: register storage-not-grown diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(storageGrownDoctorCheck); err != nil {
		panic("BUG: host-cmd: register storage-grown doctor check: " + err.Error())
	}
}
