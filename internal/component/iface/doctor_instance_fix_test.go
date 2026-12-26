// Design: docs/architecture/doctor-and-health-checks.md -- shared lost-VRF-device fix text
// Related: doctor_instance.go -- fixInstanceRestart, judgeDevice

package iface

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/core/networkinstance"
)

// VALIDATES: doctor-instance-device uses networkinstance.MissingDeviceFix(), the
// exact same function called by doctor-listener-instance-device (vrffollow.ReportWaiting),
// so the two findings never disagree on the remediation command.
// PREVENTS: a future edit changing one finding's fix without changing the other.
func TestDoctorInstanceDeviceUsesSharedMissingDeviceFix(t *testing.T) {
	assert.Equal(t, networkinstance.MissingDeviceFix(), fixInstanceRestart)
}
