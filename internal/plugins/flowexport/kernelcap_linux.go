//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: register_kernelcap_linux.go -- the init() that enrolls what this file builds
// Related: conntrack_worker.go -- the ctnetlink reader that requires nf_conntrack_netlink
//
// Flow-export conntrack export reads live connections over ctnetlink, which
// requires nf_conntrack and nf_conntrack_netlink (CONFIG_NF_CT_NETLINK).
// Enrolling it here lets the vendor module loader load both before start and
// gives doctor, start, reload, and validate one shared verdict.

package flowexport

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

const (
	kernelcapComponent = "flowexport"
	kernelBackendName  = "kernel"
)

// conntrackKernelCapability returns the kernel capability for flow-export
// conntrack table reading.
func conntrackKernelCapability() kernelcap.Capability {
	return kernelcap.Capability{
		Subsystem:    "flowexport-conntrack",
		Component:    kernelcapComponent,
		Kernel:       "CONFIG_NF_CT_NETLINK",
		ConfigLeaf:   "flow-export conntrack enabled",
		ModuleSource: kernelcap.SourceModules,
		Modules:      []string{"nf_conntrack", "nf_conntrack_netlink"},
		CodeAbsent:   codeDoctorFlowexportConntrackKernelUnavailable,
		CodeUnknown:  codeDoctorFlowexportConntrackKernelUnknown,
		Order:        766,
		InUse:        flowexportConntrackInUse,
		Probe:        flowexportConntrackProbe,
	}
}

// flowexportConntrackInUse reports whether tree enables flow-export conntrack
// export on the kernel backend.
func flowexportConntrackInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	if iface := tree.GetContainer("interface"); iface != nil {
		backend, set := iface.Get("backend")
		if set && backend != "" && backend != kernelBackendName {
			return false
		}
	}
	ct := tree.GetContainerPath("flow-export/conntrack")
	if ct == nil {
		return false
	}
	enabled, _ := ct.Get("enabled")
	return enabled == configBoolTrue
}

func flowexportConntrackProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "nf_conntrack", Config: "CONFIG_NF_CONNTRACK"},
		kernelcap.ModuleProbeSpec{Module: "nf_conntrack_netlink", Config: "CONFIG_NF_CT_NETLINK"},
	)
}
