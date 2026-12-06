//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Detail: kernelcap_linux.go -- flowexport-conntrack enrolment

package flowexport

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// VALIDATES: flowexport-conntrack declares CONFIG_NF_CT_NETLINK with
// nf_conntrack and nf_conntrack_netlink, and init() enrolls it.
// PREVENTS: flow-export conntrack running without its kernel capability enrolment.
func TestFlowexportConntrackCapabilityEnrolled(t *testing.T) {
	capDecl := conntrackKernelCapability()
	if capDecl.Subsystem != "flowexport-conntrack" {
		t.Fatalf("Subsystem = %q, want flowexport-conntrack", capDecl.Subsystem)
	}
	if capDecl.Kernel != "CONFIG_NF_CT_NETLINK" {
		t.Fatalf("Kernel = %q, want CONFIG_NF_CT_NETLINK", capDecl.Kernel)
	}
	if capDecl.ModuleSource != kernelcap.SourceModules {
		t.Fatalf("ModuleSource = %s, want modules", capDecl.ModuleSource)
	}
	if !slices.Contains(kernelcap.Enrolled(), capDecl.Subsystem) {
		t.Fatalf("%s is not enrolled by package init()", capDecl.Subsystem)
	}
}

// VALIDATES: flowexportConntrackInUse returns true only when
// flow-export/conntrack/enabled is true on the kernel backend.
// PREVENTS: disabled conntrack or VPP configs gating on ctnetlink modules.
func TestFlowexportConntrackInUse(t *testing.T) {
	if flowexportConntrackInUse(nil) {
		t.Fatal("nil tree must not use flowexport-conntrack")
	}
	if flowexportConntrackInUse(config.NewTree()) {
		t.Fatal("empty tree must not use flowexport-conntrack")
	}

	disabled := config.NewTree()
	disabled.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "false")
	if flowexportConntrackInUse(disabled) {
		t.Fatal("conntrack enabled=false must not use flowexport-conntrack")
	}

	enabled := config.NewTree()
	enabled.GetOrCreateContainer("flow-export").GetOrCreateContainer("conntrack").Set("enabled", "true")
	if !flowexportConntrackInUse(enabled) {
		t.Fatal("conntrack enabled=true on default kernel backend must use flowexport-conntrack")
	}

	enabled.GetOrCreateContainer("interface").Set("backend", "vpp")
	if flowexportConntrackInUse(enabled) {
		t.Fatal("conntrack enabled=true under interface backend vpp must not use kernel flowexport-conntrack")
	}
}
