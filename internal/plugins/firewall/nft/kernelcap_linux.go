//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: register_kernelcap_linux.go -- the init() that enrolls what this file builds
// Related: backend_linux.go -- the nftables lowering that requires these kernel features
//
// The kernel firewall backend requires CONFIG_NF_TABLES whenever a firewall block
// selects the kernel backend (the default), and CONFIG_NFT_FLOW_OFFLOAD (with
// nf_flow_table and nf_flow_table_inet) whenever a table declares a flowtable.
// Enrolling both here gives doctor, daemon start, reload, validate, and the
// vendor-kernel module loader one shared verdict.

package firewallnft

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

const (
	kernelcapComponent        = "firewall"
	subsystemFirewallNftables = "firewall-nftables"
)

// firewallKernelCapabilities returns the kernel capabilities the nftables
// firewall backend enrolls.
func firewallKernelCapabilities() []kernelcap.Capability {
	return []kernelcap.Capability{
		{
			Subsystem:    subsystemFirewallNftables,
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_NF_TABLES",
			ConfigLeaf:   "firewall",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"nf_tables"},
			CodeAbsent:   codeFirewallNftables,
			CodeUnknown:  codeFirewallNftablesUnknown,
			Order:        755,
			InUse:        firewallNftablesInUse,
			Probe:        firewallNftablesProbe,
		},
		{
			Subsystem:    "firewall-flowtable",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_NFT_FLOW_OFFLOAD",
			ConfigLeaf:   "firewall table flowtable",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"nf_flow_table", "nf_flow_table_inet", "nft_flow_offload"},
			CodeAbsent:   codeFirewallFlowtableUnavailable,
			CodeUnknown:  codeFirewallFlowtableUnknown,
			Order:        756,
			InUse:        firewallFlowtableInUse,
			Probe:        firewallFlowtableProbe,
		},
	}
}

// firewallNftablesInUse reports whether tree configures a firewall block on the
// kernel backend (default or explicit "kernel").
func firewallNftablesInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	fw := tree.GetContainer("firewall")
	if fw == nil {
		return false
	}
	backend, set := fw.Get("backend")
	// refuse-by-default: guards firewallKernelCapabilities -- YANG ze-firewall-conf defaults firewall backend to kernel when omitted, so an unset leaf uses the kernel nftables backend
	if !set {
		return true
	}
	if backend == "" {
		return true
	}
	return backend == backendName
}

// firewallFlowtableInUse reports whether tree configures at least one flowtable
// inside a firewall table on the kernel backend.
func firewallFlowtableInUse(tree *config.Tree) bool {
	if !firewallNftablesInUse(tree) {
		return false
	}
	fw := tree.GetContainer("firewall")
	for _, table := range fw.GetListOrdered("table") {
		if table.Value == nil {
			continue
		}
		if len(table.Value.GetListOrdered("flowtable")) > 0 {
			return true
		}
	}
	return false
}

func firewallNftablesProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "nf_tables", Config: "CONFIG_NF_TABLES"},
	)
}

func firewallFlowtableProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "nf_flow_table", Config: "CONFIG_NF_FLOW_TABLE"},
		kernelcap.ModuleProbeSpec{Module: "nf_flow_table_inet", Config: "CONFIG_NF_FLOW_TABLE_INET"},
		kernelcap.ModuleProbeSpec{Module: "nft_flow_offload", Config: "CONFIG_NFT_FLOW_OFFLOAD"},
	)
}
