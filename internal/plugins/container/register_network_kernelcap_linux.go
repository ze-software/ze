//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: network/tables.go -- network masquerade and published ports select different NAT expressions

package container

import (
	"net/netip"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func init() {
	const (
		netLeaf  = "container network"
		natLeaf  = "container network masquerade or instance port"
		portLeaf = "container instance port"
	)
	for _, option := range []kernelcap.Capability{ //nolint:gocritic // rangeValCopy: runs once at init; the literal stays in the range clause, where the enumeration gate reads it as the declaration of these doctor codes
		{
			Subsystem: "container-table-ip", Component: pluginName, Kernel: "CONFIG_NF_TABLES_IPV4",
			ConfigLeaf: natLeaf, InUse: containerTableInUse(true),
			CodeAbsent: "doctor-container-table-ip-unavailable", CodeUnknown: "doctor-container-table-ip-unknown",
		},
		{
			Subsystem: "container-table-ip6", Component: pluginName, Kernel: "CONFIG_NF_TABLES_IPV6",
			ConfigLeaf: natLeaf, InUse: containerTableInUse(false),
			CodeAbsent: "doctor-container-table-ip6-unavailable", CodeUnknown: "doctor-container-table-ip6-unknown",
		},
	} {
		kernelcap.MustRegisterOption(option)
	}
	for _, module := range []kernelcap.Capability{ //nolint:gocritic // rangeValCopy: runs once at init; the literal stays in the range clause, where the enumeration gate reads it as the declaration of these doctor codes
		{
			Subsystem: "container-bridge", Component: pluginName, Kernel: "CONFIG_BRIDGE", Modules: []string{"bridge"},
			ConfigLeaf: netLeaf, InUse: containerBridgeInUse,
			CodeAbsent: "doctor-container-bridge-unavailable", CodeUnknown: "doctor-container-bridge-unknown",
		},
		{
			Subsystem: "container-veth", Component: pluginName, Kernel: "CONFIG_VETH", Modules: []string{"veth"},
			ConfigLeaf: "container instance network", InUse: containerInstanceListInUse("network"),
			CodeAbsent: "doctor-container-veth-unavailable", CodeUnknown: "doctor-container-veth-unknown",
		},
		{
			Subsystem: "container-tables", Component: pluginName, Kernel: "CONFIG_NF_TABLES", Modules: []string{"nf_tables"},
			ConfigLeaf: natLeaf, InUse: containerNATInUse,
			CodeAbsent: "doctor-container-tables-unavailable", CodeUnknown: "doctor-container-tables-unknown",
		},
		{
			Subsystem: "container-nat", Component: pluginName, Kernel: "CONFIG_NF_NAT", Modules: []string{"nf_nat"},
			ConfigLeaf: natLeaf, InUse: containerNATInUse,
			CodeAbsent: "doctor-container-nat-unavailable", CodeUnknown: "doctor-container-nat-unknown",
		},
		{
			Subsystem: "container-chain-nat", Component: pluginName, Kernel: "CONFIG_NFT_NAT", Modules: []string{"nft_chain_nat"},
			ConfigLeaf: natLeaf, InUse: containerNATInUse,
			CodeAbsent: "doctor-container-chain-nat-unavailable", CodeUnknown: "doctor-container-chain-nat-unknown",
		},
		{
			Subsystem: "container-masquerade", Component: pluginName, Kernel: "CONFIG_NFT_MASQ", Modules: []string{"nft_masq"},
			ConfigLeaf: netLeaf + " masquerade", InUse: containerMasqueradeInUse,
			CodeAbsent: "doctor-container-masquerade-unavailable", CodeUnknown: "doctor-container-masquerade-unknown",
		},
		{
			Subsystem: "container-dnat", Component: pluginName, Kernel: "CONFIG_NFT_NAT", Modules: []string{"nft_nat"},
			ConfigLeaf: portLeaf, InUse: containerInstanceListInUse("port"),
			CodeAbsent: "doctor-container-dnat-unavailable", CodeUnknown: "doctor-container-dnat-unknown",
		},
		{
			Subsystem: "container-fib-ipv4", Component: pluginName, Kernel: "CONFIG_NFT_FIB_IPV4", Modules: []string{"nft_fib_ipv4"},
			ConfigLeaf: portLeaf, InUse: containerPortFamilyInUse(true),
			CodeAbsent: "doctor-container-fib-ipv4-unavailable", CodeUnknown: "doctor-container-fib-ipv4-unknown",
		},
		{
			Subsystem: "container-fib-ipv6", Component: pluginName, Kernel: "CONFIG_NFT_FIB_IPV6", Modules: []string{"nft_fib_ipv6"},
			ConfigLeaf: portLeaf, InUse: containerPortFamilyInUse(false),
			CodeAbsent: "doctor-container-fib-ipv6-unavailable", CodeUnknown: "doctor-container-fib-ipv6-unknown",
		},
	} {
		kernelcap.MustRegisterModule(module)
	}
}

func containerBridgeInUse(tree *config.Tree) bool {
	root := tree.GetContainerPath(configRoot)
	return root != nil && len(root.GetList("network")) > 0
}

func containerInstanceListInUse(list string) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		root := tree.GetContainerPath(configRoot)
		if root == nil {
			return false
		}
		for _, instance := range root.GetList(listInstance) {
			if instance == nil {
				continue
			}
			if len(instance.GetList(list)) == 0 {
				continue
			}
			if enabled, _ := instance.Get(leafEnabled); enabled != boolFalse {
				return true
			}
		}
		return false
	}
}

func containerMasqueradeInUse(tree *config.Tree) bool {
	root := tree.GetContainerPath(configRoot)
	if root == nil {
		return false
	}
	for _, network := range root.GetList("network") {
		if enabled, _ := network.Get("masquerade"); enabled != boolFalse {
			return true
		}
	}
	return false
}

// Match the generated tables. Outbound NAT follows network prefixes.
// A port with no public address uses every family of the first attachment.
func containerTableInUse(ipv4 bool) func(*config.Tree) bool {
	portInUse := containerPortFamilyInUse(ipv4)
	return func(tree *config.Tree) bool {
		root := tree.GetContainerPath(configRoot)
		if root == nil {
			return false
		}
		for _, network := range root.GetList("network") {
			if enabled, _ := network.Get("masquerade"); enabled != boolFalse && networkHasFamily(network, ipv4) {
				return true
			}
		}
		return portInUse(tree)
	}
}

// containerPortFamilyInUse reports whether any enabled instance publishes a
// port on the given family, matching the table generator's family selection.
func containerPortFamilyInUse(ipv4 bool) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		root := tree.GetContainerPath(configRoot)
		if root == nil {
			return false
		}
		networks := root.GetList("network")
		for _, instance := range root.GetList(listInstance) {
			if instance == nil {
				continue
			}
			if enabled, _ := instance.Get(leafEnabled); enabled == boolFalse {
				continue
			}
			links := instance.GetListOrdered("network")
			if len(links) == 0 {
				continue
			}
			if !networkHasFamily(networks[links[0].Key], ipv4) {
				continue
			}
			for _, port := range instance.GetList("port") {
				addresses := port.GetSlice("public-address")
				if len(addresses) == 0 {
					return true
				}
				for _, raw := range addresses {
					if addr, err := netip.ParseAddr(raw); err == nil && addr.Is4() == ipv4 {
						return true
					}
				}
			}
		}
		return false
	}
}

func networkHasFamily(network *config.Tree, ipv4 bool) bool {
	if network == nil {
		return false
	}
	for _, raw := range network.GetSlice("prefix") {
		if p, err := netip.ParsePrefix(raw); err == nil && p.Addr().Is4() == ipv4 {
			return true
		}
	}
	return false
}

func containerNATInUse(tree *config.Tree) bool {
	return containerMasqueradeInUse(tree) || containerInstanceListInUse("port")(tree)
}
