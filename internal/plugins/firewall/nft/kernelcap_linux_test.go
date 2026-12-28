//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Detail: kernelcap_linux.go -- firewall-nftables, firewall-flowtable, firewall-tproxy, firewall-socket, and firewall-fib-inet enrolments

package firewallnft

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// VALIDATES: firewall-nftables, firewall-flowtable, firewall-tproxy,
// firewall-socket, and firewall-fib-inet declare their expected kernel symbols,
// vendor modules, and dual doctor codes, and init() enrolls all five.
// PREVENTS: unenrolled firewall kernel requirements escaping start, reload,
// validate, doctor, or the vendor module loader.
func TestFirewallKernelCapabilitiesAreEnrolled(t *testing.T) {
	want := map[string]struct {
		kernel      string
		modules     []string
		codeAbsent  string
		codeUnknown string
		order       int
	}{
		"firewall-nftables": {
			kernel:      "CONFIG_NF_TABLES",
			modules:     []string{"nf_tables"},
			codeAbsent:  codeFirewallNftables,
			codeUnknown: codeFirewallNftablesUnknown,
			order:       755,
		},
		"firewall-flowtable": {
			kernel:      "CONFIG_NFT_FLOW_OFFLOAD",
			modules:     []string{"nf_flow_table", "nf_flow_table_inet", "nft_flow_offload"},
			codeAbsent:  codeFirewallFlowtableUnavailable,
			codeUnknown: codeFirewallFlowtableUnknown,
			order:       756,
		},
		"firewall-tproxy": {
			kernel:      "CONFIG_NFT_TPROXY",
			modules:     []string{"nf_tproxy_ipv4", "nf_tproxy_ipv6", "nft_tproxy"},
			codeAbsent:  codeFirewallTProxyUnavailable,
			codeUnknown: codeFirewallTProxyUnknown,
			order:       757,
		},
		"firewall-socket": {
			kernel:      "CONFIG_NFT_SOCKET",
			modules:     []string{"nf_socket_ipv4", "nf_socket_ipv6", "nft_socket"},
			codeAbsent:  codeFirewallSocketUnavailable,
			codeUnknown: codeFirewallSocketUnknown,
			order:       758,
		},
		"firewall-fib-inet": {
			kernel:      "CONFIG_NFT_FIB_INET",
			modules:     []string{"nft_fib_ipv4", "nft_fib_ipv6", "nft_fib_inet"},
			codeAbsent:  codeFirewallFIBInetUnavailable,
			codeUnknown: codeFirewallFIBInetUnknown,
			order:       760,
		},
	}
	caps := firewallKernelCapabilities()
	if len(caps) != len(want) {
		t.Fatalf("len(firewallKernelCapabilities()) = %d, want %d", len(caps), len(want))
	}
	for i := range caps {
		capability := &caps[i]
		exp, ok := want[capability.Subsystem]
		if !ok {
			t.Errorf("unexpected capability %s", capability.Subsystem)
			continue
		}
		if capability.Kernel != exp.kernel {
			t.Errorf("%s enrolls %s, want %s", capability.Subsystem, capability.Kernel, exp.kernel)
		}
		if capability.ModuleSource != kernelcap.SourceModules {
			t.Errorf("%s ModuleSource = %s, want modules", capability.Subsystem, capability.ModuleSource)
		}
		if !slices.Equal(capability.Modules, exp.modules) {
			t.Errorf("%s Modules = %v, want %v", capability.Subsystem, capability.Modules, exp.modules)
		}
		if capability.CodeAbsent != exp.codeAbsent {
			t.Errorf("%s CodeAbsent = %s, want %s", capability.Subsystem, capability.CodeAbsent, exp.codeAbsent)
		}
		if capability.CodeUnknown != exp.codeUnknown {
			t.Errorf("%s CodeUnknown = %s, want %s", capability.Subsystem, capability.CodeUnknown, exp.codeUnknown)
		}
		if capability.Order != exp.order {
			t.Errorf("%s Order = %d, want %d", capability.Subsystem, capability.Order, exp.order)
		}
		if diagnostic.Lookup(capability.CodeAbsent) == nil {
			t.Errorf("%s CodeAbsent %q is not registered", capability.Subsystem, capability.CodeAbsent)
		}
		if diagnostic.Lookup(capability.CodeUnknown) == nil {
			t.Errorf("%s CodeUnknown %q is not registered", capability.Subsystem, capability.CodeUnknown)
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

func makeFirewallTermTree(backend string, setupTerm func(term *config.Tree)) *config.Tree {
	return makeFirewallFamilyTermTree(backend, "inet", setupTerm)
}

func makeFirewallFamilyTermTree(backend, family string, setupTerm func(term *config.Tree)) *config.Tree {
	tree := config.NewTree()
	fw := tree.GetOrCreateContainer("firewall")
	if backend != "" {
		fw.Set("backend", backend)
	}
	tbl := config.NewTree()
	if family != "" {
		tbl.Set("family", family)
	}
	ch := config.NewTree()
	ch.Set("type", "filter")
	ch.Set("hook", "prerouting")
	term := config.NewTree()
	if setupTerm != nil {
		setupTerm(term)
	}
	ch.AddListEntry("term", "t1", term)
	tbl.AddListEntry("chain", "prerouting", ch)
	fw.AddListEntry("table", "intercept", tbl)
	return tree
}

// VALIDATES: AC-7 -- firewallTProxyInUse returns true only when a firewall term
// configures a tproxy action on the kernel backend.
// PREVENTS: tables without tproxy or VPP configs requiring nft_tproxy kernel
// modules.
func TestTProxyInUse(t *testing.T) {
	if firewallTProxyInUse(nil) {
		t.Fatal("nil tree must not use firewall-tproxy")
	}
	if firewallTProxyInUse(config.NewTree()) {
		t.Fatal("empty tree must not use firewall-tproxy")
	}

	absent := makeFirewallTermTree("", func(term *config.Tree) {
		term.GetOrCreateContainer("then").GetOrCreateContainer("accept")
	})
	if firewallTProxyInUse(absent) {
		t.Fatal("term without tproxy must not use firewall-tproxy")
	}

	addTProxy := func(term *config.Tree) {
		term.GetOrCreateContainer("then").GetOrCreateContainer("tproxy").Set("to-port", "12345")
	}
	if !firewallTProxyInUse(makeFirewallTermTree("", addTProxy)) {
		t.Fatal("term with tproxy on default kernel backend must use firewall-tproxy")
	}
	if !firewallTProxyInUse(makeFirewallTermTree("kernel", addTProxy)) {
		t.Fatal("term with tproxy on explicit kernel backend must use firewall-tproxy")
	}
	if firewallTProxyInUse(makeFirewallTermTree("vpp", addTProxy)) {
		t.Fatal("term with tproxy under backend vpp must not use firewall-tproxy")
	}
}

// VALIDATES: AC-7 -- firewallSocketInUse returns true only when a firewall term
// configures a socket-transparent match on the kernel backend.
// PREVENTS: tables without socket-transparent or VPP configs requiring
// nft_socket kernel modules.
func TestSocketInUse(t *testing.T) {
	if firewallSocketInUse(nil) {
		t.Fatal("nil tree must not use firewall-socket")
	}
	if firewallSocketInUse(config.NewTree()) {
		t.Fatal("empty tree must not use firewall-socket")
	}

	absent := makeFirewallTermTree("", func(term *config.Tree) {
		term.GetOrCreateContainer("when").Set("protocol", "tcp")
	})
	if firewallSocketInUse(absent) {
		t.Fatal("term without socket-transparent must not use firewall-socket")
	}

	addSocket := func(term *config.Tree) {
		term.GetOrCreateContainer("when").Set("socket-transparent", "true")
	}
	if !firewallSocketInUse(makeFirewallTermTree("", addSocket)) {
		t.Fatal("term with socket-transparent on default kernel backend must use firewall-socket")
	}
	if !firewallSocketInUse(makeFirewallTermTree("kernel", addSocket)) {
		t.Fatal("term with socket-transparent on explicit kernel backend must use firewall-socket")
	}
	if firewallSocketInUse(makeFirewallTermTree("vpp", addSocket)) {
		t.Fatal("term with socket-transparent under backend vpp must not use firewall-socket")
	}
}

// VALIDATES: spec-tproxy-intercept-4 AC-6 -- firewallFIBInetInUse returns true
// only when a family inet firewall table term uses destination-local or fib on
// the kernel backend, and false for family ip/ip6 tables, terms without FIB
// matches, or VPP configs.
// PREVENTS: family ip/ip6 tables or VPP configs requiring CONFIG_NFT_FIB_INET,
// or family inet FIB configs escaping kernelcap readiness checks.
func TestFIBInetInUse(t *testing.T) {
	if firewallFIBInetInUse(nil) {
		t.Fatal("nil tree must not use firewall-fib-inet")
	}
	if firewallFIBInetInUse(config.NewTree()) {
		t.Fatal("empty tree must not use firewall-fib-inet")
	}

	absent := makeFirewallTermTree("", func(term *config.Tree) {
		term.GetOrCreateContainer("when").Set("protocol", "tcp")
	})
	if firewallFIBInetInUse(absent) {
		t.Fatal("inet term without destination-local or fib must not use firewall-fib-inet")
	}

	addDestLocal := func(term *config.Tree) {
		term.GetOrCreateContainer("when").Set("destination-local", "")
	}
	addFIB := func(term *config.Tree) {
		fib := term.GetOrCreateContainer("when").GetOrCreateContainer("fib")
		fib.Set("lookup", "destination-address")
		fib.SetSlice("type", []string{"local"})
	}

	if !firewallFIBInetInUse(makeFirewallFamilyTermTree("", "inet", addDestLocal)) {
		t.Fatal("inet term with destination-local on default kernel backend must use firewall-fib-inet")
	}
	if !firewallFIBInetInUse(makeFirewallFamilyTermTree("kernel", "inet", addDestLocal)) {
		t.Fatal("inet term with destination-local on explicit kernel backend must use firewall-fib-inet")
	}
	if !firewallFIBInetInUse(makeFirewallFamilyTermTree("", "inet", addFIB)) {
		t.Fatal("inet term with fib on default kernel backend must use firewall-fib-inet")
	}
	if !firewallFIBInetInUse(makeFirewallFamilyTermTree("kernel", "inet", addFIB)) {
		t.Fatal("inet term with fib on explicit kernel backend must use firewall-fib-inet")
	}
	if firewallFIBInetInUse(makeFirewallFamilyTermTree("vpp", "inet", addDestLocal)) {
		t.Fatal("inet term with destination-local under backend vpp must not use firewall-fib-inet")
	}
	if firewallFIBInetInUse(makeFirewallFamilyTermTree("vpp", "inet", addFIB)) {
		t.Fatal("inet term with fib under backend vpp must not use firewall-fib-inet")
	}
	if firewallFIBInetInUse(makeFirewallFamilyTermTree("", "ip", addDestLocal)) {
		t.Fatal("family ip term with destination-local must not require firewall-fib-inet")
	}
	if firewallFIBInetInUse(makeFirewallFamilyTermTree("", "ip6", addFIB)) {
		t.Fatal("family ip6 term with fib must not require firewall-fib-inet")
	}
}

// VALIDATES: spec-vrf-7-firewall-and-conntrack -- firewall-conntrack-zones
// enrolls CONFIG_NF_CONNTRACK_ZONES as a built-in option with its dual doctor
// codes registered.
// PREVENTS: VRF conntrack-zone support missing readiness checks in ze doctor.
func TestFirewallConntrackZonesCapabilityEnrolled(t *testing.T) {
	const subsystem = "firewall-conntrack-zones"
	var found *kernelcap.Capability
	caps := kernelcap.Capabilities()
	for i := range caps {
		if caps[i].Subsystem == subsystem {
			found = &caps[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("%s is not enrolled in kernelcap", subsystem)
	}
	if found.Kernel != "CONFIG_NF_CONNTRACK_ZONES" {
		t.Errorf("Kernel = %q, want CONFIG_NF_CONNTRACK_ZONES", found.Kernel)
	}
	if found.ModuleSource != kernelcap.SourceBuiltIn {
		t.Errorf("ModuleSource = %s, want built-in", found.ModuleSource)
	}
	if found.CodeAbsent != codeFirewallConntrackZonesUnavailable {
		t.Errorf("CodeAbsent = %q, want %q", found.CodeAbsent, codeFirewallConntrackZonesUnavailable)
	}
	if found.CodeUnknown != codeFirewallConntrackZonesUnknown {
		t.Errorf("CodeUnknown = %q, want %q", found.CodeUnknown, codeFirewallConntrackZonesUnknown)
	}
	if diagnostic.Lookup(found.CodeAbsent) == nil {
		t.Errorf("CodeAbsent %q is not registered", found.CodeAbsent)
	}
	if diagnostic.Lookup(found.CodeUnknown) == nil {
		t.Errorf("CodeUnknown %q is not registered", found.CodeUnknown)
	}
}

// VALIDATES: firewallConntrackZonesInUse activates only when at least one
// named network instance is configured and the effective firewall backend is
// kernel (including configs with no firewall {} block).
// PREVENTS: non-VRF or VPP configs requiring CONFIG_NF_CONNTRACK_ZONES, or
// VRF configs without firewall {} skipping CONFIG_NF_CONNTRACK_ZONES.
func TestFirewallConntrackZonesInUse(t *testing.T) {
	if firewallConntrackZonesInUse(nil) {
		t.Fatal("nil tree must not require CONFIG_NF_CONNTRACK_ZONES")
	}
	if firewallConntrackZonesInUse(config.NewTree()) {
		t.Fatal("empty tree must not require CONFIG_NF_CONNTRACK_ZONES")
	}

	// Default/non-VRF firewall config must not require CONFIG_NF_CONNTRACK_ZONES.
	fwOnly := config.NewTree()
	fwOnly.GetOrCreateContainer("firewall").Set("backend", "kernel")
	if firewallConntrackZonesInUse(fwOnly) {
		t.Fatal("non-VRF firewall config must not require CONFIG_NF_CONNTRACK_ZONES")
	}

	// Named network instance without firewall {} defaults to kernel.
	vrfOnly := config.NewTree()
	vrfInst := config.NewTree()
	vrfInst.Set("table", "1001")
	vrfOnly.GetOrCreateContainer("network").AddListEntry("instance", "red", vrfInst)
	if !firewallConntrackZonesInUse(vrfOnly) {
		t.Fatal("named network instance on default kernel backend must require CONFIG_NF_CONNTRACK_ZONES")
	}

	// Explicit firewall backend kernel.
	vrfKernel := config.NewTree()
	instK := config.NewTree()
	instK.Set("table", "1001")
	vrfKernel.GetOrCreateContainer("network").AddListEntry("instance", "red", instK)
	vrfKernel.GetOrCreateContainer("firewall").Set("backend", "kernel")
	if !firewallConntrackZonesInUse(vrfKernel) {
		t.Fatal("named network instance with firewall backend kernel must require CONFIG_NF_CONNTRACK_ZONES")
	}

	// Explicit firewall backend vpp.
	vrfFwVPP := config.NewTree()
	instFV := config.NewTree()
	instFV.Set("table", "1001")
	vrfFwVPP.GetOrCreateContainer("network").AddListEntry("instance", "red", instFV)
	vrfFwVPP.GetOrCreateContainer("firewall").Set("backend", "vpp")
	if firewallConntrackZonesInUse(vrfFwVPP) {
		t.Fatal("named network instance with firewall backend vpp must not require CONFIG_NF_CONNTRACK_ZONES")
	}

	// No firewall block, interface backend vpp.
	vrfIfaceVPP := config.NewTree()
	instIV := config.NewTree()
	instIV.Set("table", "1001")
	vrfIfaceVPP.GetOrCreateContainer("network").AddListEntry("instance", "red", instIV)
	vrfIfaceVPP.GetOrCreateContainer("interface").Set("backend", "vpp")
	if firewallConntrackZonesInUse(vrfIfaceVPP) {
		t.Fatal("named network instance with interface backend vpp must not require CONFIG_NF_CONNTRACK_ZONES")
	}
}
