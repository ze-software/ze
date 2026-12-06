//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Detail: kernelcap_linux.go -- flowexport-sampling enrolment

package sampling

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// VALIDATES: flowexport-sampling declares CONFIG_NET_ACT_SAMPLE with its four
// vendor modules and init() enrolls it.
// PREVENTS: flow sampling running without its kernel capability enrolment.
func TestFlowexportSamplingCapabilityEnrolled(t *testing.T) {
	capDecl := samplingKernelCapability()
	if capDecl.Subsystem != "flowexport-sampling" {
		t.Fatalf("Subsystem = %q, want flowexport-sampling", capDecl.Subsystem)
	}
	if capDecl.Kernel != "CONFIG_NET_ACT_SAMPLE" {
		t.Fatalf("Kernel = %q, want CONFIG_NET_ACT_SAMPLE", capDecl.Kernel)
	}
	if capDecl.ModuleSource != kernelcap.SourceModules {
		t.Fatalf("ModuleSource = %s, want modules", capDecl.ModuleSource)
	}
	if !slices.Contains(kernelcap.Enrolled(), capDecl.Subsystem) {
		t.Fatalf("%s is not enrolled by package init()", capDecl.Subsystem)
	}
}

// VALIDATES: flowexportSamplingInUse returns true only when flow-export
// sampling configures at least one interface on the kernel backend.
// PREVENTS: configs without sampling or on VPP triggering act_sample/psample
// checks or module loads.
func TestFlowexportSamplingInUse(t *testing.T) {
	if flowexportSamplingInUse(nil) {
		t.Fatal("nil tree must not use flowexport-sampling")
	}
	if flowexportSamplingInUse(config.NewTree()) {
		t.Fatal("empty tree must not use flowexport-sampling")
	}

	emptySampling := config.NewTree()
	emptySampling.GetOrCreateContainer("flow-export").GetOrCreateContainer("sampling")
	if flowexportSamplingInUse(emptySampling) {
		t.Fatal("empty sampling container must not use flowexport-sampling")
	}

	withIface := config.NewTree()
	entry := config.NewTree()
	entry.Set("rate", "1000")
	withIface.GetOrCreateContainer("flow-export").GetOrCreateContainer("sampling").AddListEntry("interface", "eth0", entry)
	if !flowexportSamplingInUse(withIface) {
		t.Fatal("sampling with configured interface on default kernel backend must use flowexport-sampling")
	}

	withIface.GetOrCreateContainer("interface").Set("backend", "vpp")
	if flowexportSamplingInUse(withIface) {
		t.Fatal("sampling with interface backend vpp must not use kernel flowexport-sampling")
	}
}
