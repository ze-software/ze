//go:build zetest

// Design: docs/research/vpp-deployment-reference.md -- zetest-only VPP systemd supervision overrides.
// Overview: unit_doctor.go -- host start method detection and systemd template checks.
// Related: systemd_test_override_prod.go -- shipped builds ignore systemd test overrides.

package vpp

import (
	"strings"

	"github.com/ze-software/ze/internal/core/env"
)

const (
	envVPPSystemdMode = "ze.test.vpp.systemd"
	envVPPSystemdRoot = "ze.test.vpp.systemd-root"
	envVPPUnitName    = "ze.test.vpp.unit-name"
	envVPPExecCaps    = "ze.test.vpp.exec-caps"
	envVPPSysctlRoot  = "ze.test.vpp.sysctl-root"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPSystemdMode,
	Type:        envTypeString,
	Description: "Override systemd unit supervision mode for tests (on, off)",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPSystemdRoot,
	Type:        envTypeString,
	Description: "Override root prefix for VPP systemd unit and polkit rule checks in tests",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPUnitName,
	Type:        envTypeString,
	Description: "Override ze-vpp@<release>.service unit name for tests",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPExecCaps,
	Type:        envTypeString,
	Description: "Set to ok in zetest stub tests to bypass Linux exec capability probe",
	Private:     true,
})

var _ = env.MustRegister(env.EnvEntry{
	Key:         envVPPSysctlRoot,
	Type:        envTypeString,
	Description: "Override proc sysctl root read by verifyProcRmemMaxFloor in zetest stub tests",
	Private:     true,
})

func forcedVPPSystemdMode() string {
	return env.Get(envVPPSystemdMode)
}

func forcedVPPSystemdRoot() string {
	return env.Get(envVPPSystemdRoot)
}

func forcedVPPUnitName() string {
	return env.Get(envVPPUnitName)
}

func forcedVPPExecCapsOK() bool {
	return strings.EqualFold(strings.TrimSpace(env.Get(envVPPExecCaps)), "ok")
}

func forcedVPPSysctlRoot() string {
	return strings.TrimSpace(env.Get(envVPPSysctlRoot))
}
