//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: register_kernelcap_linux.go -- the init() that enrolls what this file builds
// Related: conntrack_helpers.go -- conntrackHelpers, the single table these enrolments derive from
//
// Each conntrack helper in conntrackHelpers gets one kernel capability
// enrolment derived directly from that table (no second hand-written list).
// On Ze's kernel every helper is built in; on a vendor kernel the unified
// module loader loads nf_conntrack_<helper> before the start gate judges.

package system

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// conntrackHelperKernelCapabilities derives one kernelcap.Capability per
// helper declared in conntrackHelpers.
func conntrackHelperKernelCapabilities() []kernelcap.Capability {
	caps := make([]kernelcap.Capability, 0, len(conntrackHelpers))
	for _, helper := range conntrackHelpers {
		caps = append(caps, conntrackHelperCapability(helper))
	}
	return caps
}

func conntrackHelperCapability(helper ConntrackHelper) kernelcap.Capability {
	underscore := strings.ReplaceAll(helper.Name, "-", "_")
	module := "nf_conntrack_" + underscore
	kernelSym := "CONFIG_NF_CONNTRACK_" + strings.ToUpper(underscore)
	return kernelcap.Capability{
		Subsystem:    "conntrack-helper-" + helper.Name,
		Component:    doctorComponentSystem,
		Kernel:       kernelSym,
		ConfigLeaf:   "system conntrack module " + helper.Name,
		ModuleSource: kernelcap.SourceModules,
		Modules:      []string{module},
		CodeAbsent:   CodeDoctorConntrackHelperUnavailable,
		CodeUnknown:  codeDoctorConntrackHelperUnknown,
		Order:        770,
		InUse:        conntrackHelperInUse(helper.Name),
		Probe: func() kernelcap.Result {
			return kernelcap.ProbeModules(
				kernelcap.ModuleProbeSpec{Module: module, Config: kernelSym},
			)
		},
	}
}

// conntrackHelperInUse reports whether tree lists helperName under
// `system conntrack module`.
func conntrackHelperInUse(helperName string) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		if tree == nil {
			return false
		}
		ct := tree.GetContainerPath("system/conntrack")
		if ct == nil {
			return false
		}
		return slices.Contains(ct.GetSlice("module"), helperName)
	}
}
