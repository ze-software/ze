//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Detail: kernelcap_linux.go -- firewall-nftables and firewall-flowtable enrolments

package firewallnft

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// VALIDATES: firewall-nftables and firewall-flowtable declare their expected
// kernel symbols and vendor modules, and init() enrolls both.
// PREVENTS: unenrolled firewall kernel requirements escaping start, reload,
// validate, doctor, or the vendor module loader.
func TestFirewallKernelCapabilitiesAreEnrolled(t *testing.T) {
	want := map[string]string{
		"firewall-nftables":  "CONFIG_NF_TABLES",
		"firewall-flowtable": "CONFIG_NFT_FLOW_OFFLOAD",
	}
	caps := firewallKernelCapabilities()
	for i := range caps {
		capability := &caps[i]
		kernel, ok := want[capability.Subsystem]
		if !ok {
			t.Errorf("unexpected capability %s", capability.Subsystem)
			continue
		}
		if capability.Kernel != kernel {
			t.Errorf("%s enrolls %s, want %s", capability.Subsystem, capability.Kernel, kernel)
		}
		if capability.ModuleSource != kernelcap.SourceModules {
			t.Errorf("%s ModuleSource = %s, want modules", capability.Subsystem, capability.ModuleSource)
		}
	}
	enrolled := kernelcap.Enrolled()
	for subsystem := range want {
		if !slices.Contains(enrolled, subsystem) {
			t.Errorf("%s is not enrolled by package init()", subsystem)
		}
	}
}

// VALIDATES: firewallNftablesInUse returns true only when a firewall container
// is configured on the kernel backend (default or explicit "kernel").
// PREVENTS: VPP firewall configs or firewall-free configs triggering kernel
// nf_tables checks or module loads.
func TestFirewallNftablesInUse(t *testing.T) {
	if firewallNftablesInUse(nil) {
		t.Fatal("nil tree must not use firewall-nftables")
	}
	if firewallNftablesInUse(config.NewTree()) {
		t.Fatal("empty tree must not use firewall-nftables")
	}

	defaulted := config.NewTree()
	defaulted.GetOrCreateContainer("firewall")
	if !firewallNftablesInUse(defaulted) {
		t.Fatal("firewall container with default backend must use firewall-nftables")
	}

	explicitKernel := config.NewTree()
	explicitKernel.GetOrCreateContainer("firewall").Set("backend", "kernel")
	if !firewallNftablesInUse(explicitKernel) {
		t.Fatal("firewall container with backend kernel must use firewall-nftables")
	}

	vpp := config.NewTree()
	vpp.GetOrCreateContainer("firewall").Set("backend", "vpp")
	if firewallNftablesInUse(vpp) {
		t.Fatal("firewall container with backend vpp must not use firewall-nftables")
	}
}

// VALIDATES: AC-18 firewallFlowtableInUse returns true only when a firewall
// table declares at least one flowtable entry on the kernel backend.
// PREVENTS: tables without flowtables or VPP configs requiring flow-offload
// kernel modules.
func TestFlowtableInUse(t *testing.T) {
	if firewallFlowtableInUse(nil) {
		t.Fatal("nil tree must not use firewall-flowtable")
	}
	if firewallFlowtableInUse(config.NewTree()) {
		t.Fatal("empty tree must not use firewall-flowtable")
	}

	noFlowtable := config.NewTree()
	tbl := config.NewTree()
	tbl.Set("family", "inet")
	noFlowtable.GetOrCreateContainer("firewall").AddListEntry("table", "filter", tbl)
	if firewallFlowtableInUse(noFlowtable) {
		t.Fatal("firewall table without flowtable must not use firewall-flowtable")
	}

	withFlowtable := config.NewTree()
	tblWithFT := config.NewTree()
	tblWithFT.Set("family", "inet")
	ft := config.NewTree()
	ft.Set("hook", "ingress")
	ft.Set("priority", "0")
	tblWithFT.AddListEntry("flowtable", "fastpath", ft)
	withFlowtable.GetOrCreateContainer("firewall").AddListEntry("table", "filter", tblWithFT)
	if !firewallFlowtableInUse(withFlowtable) {
		t.Fatal("firewall table declaring a flowtable on default kernel backend must use firewall-flowtable")
	}

	vppWithFlowtable := config.NewTree()
	fwVPP := vppWithFlowtable.GetOrCreateContainer("firewall")
	fwVPP.Set("backend", "vpp")
	tblVPP := config.NewTree()
	tblVPP.AddListEntry("flowtable", "fastpath", config.NewTree())
	fwVPP.AddListEntry("table", "filter", tblVPP)
	if firewallFlowtableInUse(vppWithFlowtable) {
		t.Fatal("firewall flowtable under backend vpp must not use firewall-flowtable")
	}
}
