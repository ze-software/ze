// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: kernelcap_linux.go -- the capabilities and their probes
// Related: register.go -- the plugin registration, which publishes the codes the enrolments name
//
// The container plugin enrolls what it needs of the kernel from here. The
// enrolment is Linux-only because containers are.

//go:build linux

package container

import (
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// doctorDepFilesystem names the shared filesystem doctor check that host
// container checks depend on.
const doctorDepFilesystem = "filesystem"

//nolint:gochecknoinits // registration: the kernel capability and doctor registries name no feature, so the owner enrolls them
func init() {
	caps := containerKernelCapabilities()
	for i := range caps {
		kernelcap.MustRegister(caps[i])
	}
	cgroupCheck := diagnostic.DoctorCheck{
		Name:         "container-cgroup",
		Phase:        diagnostic.DoctorPhasePostConfig,
		Order:        789,
		Component:    pluginName,
		Dependencies: []string{doctorDepFilesystem},
		Platforms:    []string{diagnostic.DoctorPlatformAny},
		Codes:        []string{codeCgroupUnavailable},
		Check:        checkContainerCgroup,
	}
	if err := diagnostic.RegisterDoctorCheck(cgroupCheck); err != nil {
		panic("BUG: container: doctor check container-cgroup registration failed: " + err.Error())
	}
	registerHostDoctorChecks()
}
