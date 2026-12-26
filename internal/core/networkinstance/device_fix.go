// Design: docs/architecture/doctor-and-health-checks.md -- shared remediation for a lost VRF device
// Related: ../../../component/iface/doctor_instance.go -- doctor-instance-device uses this fix
// Related: ../vrffollow/report.go -- doctor-listener-instance-device uses this fix

package networkinstance

// missingDeviceFix brings the kernel back to the running configuration. A
// reload of a configuration that did not change applies nothing, so it is no
// fix.
const missingDeviceFix = "ze request restart"

// MissingDeviceFix returns the operator command that restores a lost VRF
// device from the running configuration. Both doctor-instance-device and
// doctor-listener-instance-device call this function so the two findings
// never disagree.
func MissingDeviceFix() string {
	return missingDeviceFix
}
