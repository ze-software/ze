//go:build !zetest

// Design: docs/research/vpp-deployment-reference.md -- shipped builds ignore VPP systemd test overrides.
// Overview: unit_doctor.go -- host start method detection and systemd template checks.
// Related: systemd_test_override_zetest.go -- zetest-only systemd supervision overrides.

package vpp

func forcedVPPSystemdMode() string {
	return ""
}

func forcedVPPSystemdRoot() string {
	return ""
}

func forcedVPPUnitName() string {
	return ""
}

func forcedVPPExecCapsOK() bool {
	return false
}

func forcedVPPSysctlRoot() string {
	return ""
}
