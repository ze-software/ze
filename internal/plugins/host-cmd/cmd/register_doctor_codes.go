// Design: docs/architecture/doctor-and-health-checks.md -- doctor diagnostic codes owned by host-cmd.
// Related: storage_grown_doctor.go -- storage-grown doctor check implementation
// Related: kernel_audit_doctor.go -- host-kernel-audit doctor check implementation

package cmd

import "github.com/ze-software/ze/internal/core/diagnostic"

const (
	codeDoctorStorageNotGrown             = "doctor-storage-not-grown"
	codeDoctorHostKernelManifestMalformed = "doctor-host-kernel-manifest-malformed"
	codeDoctorHostKernelDiscrepancy       = "doctor-host-kernel-discrepancy"
)

var (
	storageNotGrownCodeMeta = diagnostic.CodeMeta{
		Code:        codeDoctorStorageNotGrown,
		Title:       "Persistent storage is smaller than its disk",
		Description: "On an appliance, the persistent partition or its filesystem does not reach the end of the disk, so the rest of the disk is not used. The installer grows both when it installs a system. A system that was written to its disk another way, or whose growth failed at install, keeps the size of the image. Run request system storage grow to grow the storage with no reboot, and show host | storage to read the sizes. The same code is reported as a warning when the sizes cannot be read, because the storage may then be smaller than its disk.",
		Examples:    []string{"ze doctor '|' json", "ze request system storage grow", "ze show host | storage"},
	}
	kernelManifestMalformedCodeMeta = diagnostic.CodeMeta{
		Code:        codeDoctorHostKernelManifestMalformed,
		Title:       "Appliance kernel build manifest is malformed",
		Description: "On a Ze appliance, /etc/ze/kernel-manifest.json in the active read-only root slot is unreadable, oversized, invalid JSON, uses an unsupported schema version, or omits required fields, so running kernel provenance cannot be verified. Inspect the parse error with show system kernel | provenance and rebuild or redeploy the appliance image.",
		Examples:    []string{"ze doctor | json", "ze show system kernel | provenance"},
	}
	kernelDiscrepancyCodeMeta = diagnostic.CodeMeta{
		Code:        codeDoctorHostKernelDiscrepancy,
		Title:       "Running kernel does not match installed appliance kernel manifest",
		Description: "On a Ze appliance, the running Linux kernel release, architecture, ELF build-id, config SHA-256, or installed /lib/modules directory differs from /etc/ze/kernel-manifest.json in the active root slot, which indicates a partial update, slot rollback, or unverified kernel. Inspect each mismatched field with show system kernel | verification.",
		Examples:    []string{"ze doctor | json", "ze show system kernel | verification"},
	}
)

func init() {
	if err := diagnostic.Register(storageNotGrownCodeMeta); err != nil {
		panic("BUG: host-cmd: register storage-not-grown diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(storageGrownDoctorCheck); err != nil {
		panic("BUG: host-cmd: register storage-grown doctor check: " + err.Error())
	}
	if err := diagnostic.Register(kernelManifestMalformedCodeMeta); err != nil {
		panic("BUG: host-cmd: register host-kernel-manifest-malformed diagnostic code: " + err.Error())
	}
	if err := diagnostic.Register(kernelDiscrepancyCodeMeta); err != nil {
		panic("BUG: host-cmd: register host-kernel-discrepancy diagnostic code: " + err.Error())
	}
	if err := diagnostic.RegisterDoctorCheck(kernelAuditDoctorCheck); err != nil {
		panic("BUG: host-cmd: register host-kernel-audit doctor check: " + err.Error())
	}
}
