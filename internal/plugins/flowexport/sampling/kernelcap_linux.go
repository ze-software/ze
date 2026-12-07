//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: register_kernelcap_linux.go -- the init() that enrolls what this file builds
// Related: tc_linux.go -- SetupSampling (clsact, matchall, act_sample)
// Related: psample_linux.go -- NewPsampleReader (psample generic netlink family)
//
// Flow-export packet sampling installs a tc matchall filter with an act_sample
// action on the clsact ingress hook and receives sampled frames over the psample
// generic netlink family. Enrolling all four modules here gives doctor, start,
// reload, validate, and the vendor module loader one shared verdict.

package sampling

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

const (
	kernelcapComponent = "flowexport"
	kernelBackendName  = "kernel"
)

// samplingKernelCapability returns the kernel capability for tc filter packet sampling.
func samplingKernelCapability() kernelcap.Capability {
	return kernelcap.Capability{
		Subsystem:    "flowexport-sampling",
		Component:    kernelcapComponent,
		Kernel:       "CONFIG_NET_ACT_SAMPLE",
		ConfigLeaf:   "flow-export sampling interface",
		ModuleSource: kernelcap.SourceModules,
		Modules:      []string{"act_sample", "psample", "sch_ingress", "cls_matchall"},
		CodeAbsent:   codeDoctorFlowexportSamplingUnavailable,
		CodeUnknown:  codeDoctorFlowexportSamplingUnknown,
		Order:        765,
		InUse:        flowexportSamplingInUse,
		Probe:        flowexportSamplingProbe,
	}
}

// flowexportSamplingInUse reports whether tree configures at least one sampled
// interface under flow-export sampling on the kernel interface backend.
func flowexportSamplingInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	if iface := tree.GetContainer("interface"); iface != nil {
		backend, set := iface.Get("backend")
		if set && backend != "" && backend != kernelBackendName {
			return false
		}
	}
	sampling := tree.GetContainerPath("flow-export/sampling")
	if sampling == nil {
		return false
	}
	return len(sampling.GetListOrdered("interface")) > 0
}

func flowexportSamplingProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "act_sample", Config: "CONFIG_NET_ACT_SAMPLE"},
		kernelcap.ModuleProbeSpec{Module: "psample", Config: "CONFIG_PSAMPLE"},
		kernelcap.ModuleProbeSpec{Module: "sch_ingress", Config: "CONFIG_NET_SCH_INGRESS"},
		kernelcap.ModuleProbeSpec{Module: "cls_matchall", Config: "CONFIG_NET_CLS_MATCHALL"},
	)
}
