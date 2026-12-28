//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: register_kernelcap_linux.go -- the init() that enrolls what this file builds
// Related: backend_linux.go -- the nftables lowering that requires these kernel features
//
// The kernel firewall backend requires CONFIG_NF_TABLES whenever a firewall block
// selects the kernel backend (the default), CONFIG_NFT_FLOW_OFFLOAD (with
// nf_flow_table and nf_flow_table_inet) whenever a table declares a flowtable,
// CONFIG_NFT_TPROXY (with nf_tproxy_ipv4 and nf_tproxy_ipv6) whenever a term
// uses the tproxy action, CONFIG_NFT_SOCKET (with nf_socket_ipv4 and
// nf_socket_ipv6) whenever a term uses the socket-transparent match,
// and CONFIG_NFT_FIB_INET (with nft_fib_ipv4 and nft_fib_ipv6) whenever a
// family inet table term uses destination-local or fib. When named network
// instances exist on the kernel backend, ze_vrf_conntrack also requires
// CONFIG_NF_CONNTRACK_ZONES (enrolled via MustRegisterOption in
// register_kernelcap_linux.go). Enrolling all of them here gives doctor, daemon
// start, reload, validate, and the vendor-kernel module loader one shared
// verdict.

package firewallnft

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

const (
	kernelcapComponent                    = "firewall"
	subsystemFirewallNftables             = "firewall-nftables"
	configNFTables                        = "CONFIG_NF_TABLES"
	moduleNFTables                        = "nf_tables"
	nftFIBIPv4Module                      = "nft_fib_ipv4"
	nftFIBIPv6Module                      = "nft_fib_ipv6"
	containerWhen                         = "when"
	codeFirewallConntrackZonesUnavailable = "doctor-firewall-conntrack-zones-unavailable"
	codeFirewallConntrackZonesUnknown     = "doctor-firewall-conntrack-zones-unknown"
)

// firewallKernelCapabilities returns the kernel capabilities the nftables
// firewall backend enrolls.
func firewallKernelCapabilities() []kernelcap.Capability {
	return []kernelcap.Capability{
		{
			Subsystem:    subsystemFirewallNftables,
			Component:    kernelcapComponent,
			Kernel:       configNFTables,
			ConfigLeaf:   "firewall",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{moduleNFTables},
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
		{
			Subsystem:    "firewall-tproxy",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_NFT_TPROXY",
			ConfigLeaf:   "firewall table chain term then tproxy",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"nf_tproxy_ipv4", "nf_tproxy_ipv6", "nft_tproxy"},
			CodeAbsent:   codeFirewallTProxyUnavailable,
			CodeUnknown:  codeFirewallTProxyUnknown,
			Order:        757,
			InUse:        firewallTProxyInUse,
			Probe:        firewallTProxyProbe,
		},
		{
			Subsystem:    "firewall-socket",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_NFT_SOCKET",
			ConfigLeaf:   "firewall table chain term when socket-transparent",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"nf_socket_ipv4", "nf_socket_ipv6", "nft_socket"},
			CodeAbsent:   codeFirewallSocketUnavailable,
			CodeUnknown:  codeFirewallSocketUnknown,
			Order:        758,
			InUse:        firewallSocketInUse,
			Probe:        firewallSocketProbe,
		},
		{
			Subsystem:    "firewall-fib-inet",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_NFT_FIB_INET",
			ConfigLeaf:   "firewall table chain term when destination-local or fib",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{nftFIBIPv4Module, nftFIBIPv6Module, "nft_fib_inet"},
			CodeAbsent:   codeFirewallFIBInetUnavailable,
			CodeUnknown:  codeFirewallFIBInetUnknown,
			Order:        760,
			InUse:        firewallFIBInetInUse,
			Probe:        firewallFIBInetProbe,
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
		kernelcap.ModuleProbeSpec{Module: moduleNFTables, Config: configNFTables},
	)
}

func firewallFlowtableProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "nf_flow_table", Config: "CONFIG_NF_FLOW_TABLE"},
		kernelcap.ModuleProbeSpec{Module: "nf_flow_table_inet", Config: "CONFIG_NF_FLOW_TABLE_INET"},
		kernelcap.ModuleProbeSpec{Module: "nft_flow_offload", Config: "CONFIG_NFT_FLOW_OFFLOAD"},
	)
}

// firewallHasTermMatching reports whether tree configures at least one firewall
// term on the kernel backend satisfying pred.
func firewallHasTermMatching(tree *config.Tree, pred func(term *config.Tree) bool) bool {
	return firewallHasTableTermMatching(tree, nil, pred)
}

// firewallHasTableTermMatching reports whether tree configures at least one
// firewall term on the kernel backend whose enclosing table satisfies tablePred
// (when non-nil) and whose term satisfies termPred.
func firewallHasTableTermMatching(tree *config.Tree, tablePred, termPred func(*config.Tree) bool) bool {
	if !firewallNftablesInUse(tree) {
		return false
	}
	fw := tree.GetContainer(kernelcapComponent)
	for _, table := range fw.GetListOrdered("table") {
		if table.Value == nil {
			continue
		}
		if tablePred != nil {
			if !tablePred(table.Value) {
				continue
			}
		}
		for _, chain := range table.Value.GetListOrdered("chain") {
			if chain.Value == nil {
				continue
			}
			for _, term := range chain.Value.GetListOrdered("term") {
				if term.Value == nil {
					continue
				}
				if termPred(term.Value) {
					return true
				}
			}
		}
	}
	return false
}

// firewallTProxyInUse reports whether tree configures at least one term with a
// tproxy action on the kernel backend.
func firewallTProxyInUse(tree *config.Tree) bool {
	return firewallHasTermMatching(tree, func(term *config.Tree) bool {
		then := term.GetContainer("then")
		if then == nil {
			return false
		}
		return then.GetContainer("tproxy") != nil
	})
}

// firewallSocketInUse reports whether tree configures at least one term with a
// socket-transparent match on the kernel backend.
func firewallSocketInUse(tree *config.Tree) bool {
	return firewallHasTermMatching(tree, func(term *config.Tree) bool {
		when := term.GetContainer(containerWhen)
		if when == nil {
			return false
		}
		_, ok := when.Get("socket-transparent")
		return ok
	})
}

// firewallFIBInetInUse reports whether tree configures at least one term using
// destination-local or fib inside a family inet firewall table on the kernel
// backend.
func firewallFIBInetInUse(tree *config.Tree) bool {
	return firewallHasTableTermMatching(tree, func(table *config.Tree) bool {
		family, ok := table.Get("family")
		if !ok {
			return false
		}
		return family == "inet"
	}, func(term *config.Tree) bool {
		when := term.GetContainer(containerWhen)
		if when == nil {
			return false
		}
		if _, ok := when.Get("destination-local"); ok {
			return true
		}
		return when.GetContainer("fib") != nil
	})
}

func firewallFIBInetProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: nftFIBIPv4Module, Config: "CONFIG_NFT_FIB_IPV4"},
		kernelcap.ModuleProbeSpec{Module: nftFIBIPv6Module, Config: "CONFIG_NFT_FIB_IPV6"},
		kernelcap.ModuleProbeSpec{Module: "nft_fib_inet", Config: "CONFIG_NFT_FIB_INET"},
	)
}

func firewallTProxyProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "nf_tproxy_ipv4", Config: "CONFIG_NF_TPROXY_IPV4"},
		kernelcap.ModuleProbeSpec{Module: "nf_tproxy_ipv6", Config: "CONFIG_NF_TPROXY_IPV6"},
		kernelcap.ModuleProbeSpec{Module: "nft_tproxy", Config: "CONFIG_NFT_TPROXY"},
	)
}

func firewallSocketProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "nf_socket_ipv4", Config: "CONFIG_NF_SOCKET_IPV4"},
		kernelcap.ModuleProbeSpec{Module: "nf_socket_ipv6", Config: "CONFIG_NF_SOCKET_IPV6"},
		kernelcap.ModuleProbeSpec{Module: "nft_socket", Config: "CONFIG_NFT_SOCKET"},
	)
}

// firewallConntrackZonesInUse reports whether tree configures at least one
// named network instance on the kernel firewall backend (explicit "kernel" or
// defaulted when firewall is omitted and interface backend is not non-kernel).
// Non-VRF configurations require no CONFIG_NF_CONNTRACK_ZONES support.
func firewallConntrackZonesInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	network := tree.GetContainer("network")
	if network == nil {
		return false
	}
	if len(network.GetList("instance")) == 0 {
		return false
	}
	if fw := tree.GetContainer(kernelcapComponent); fw != nil {
		backend, set := fw.Get("backend")
		if set {
			if backend != "" {
				return backend == backendName
			}
		}
	}
	if iface := tree.GetContainer("interface"); iface != nil {
		backend, set := iface.Get("backend")
		if set {
			if backend != "" {
				return backend == backendName
			}
		}
	}
	return true
}
