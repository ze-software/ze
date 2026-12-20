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
		netLeaf = "container network"
		natLeaf = "container network masquerade or instance port"
	)
	kernelcap.MustRegisterOption("container-table-ip", pluginName, "CONFIG_NF_TABLES_IPV4", natLeaf, containerTableInUse(true))
	kernelcap.MustRegisterOption("container-table-ip6", pluginName, "CONFIG_NF_TABLES_IPV6", natLeaf, containerTableInUse(false))
	kernelcap.MustRegisterModule("container-bridge", pluginName, "CONFIG_BRIDGE", "bridge", netLeaf, containerBridgeInUse)
	kernelcap.MustRegisterModule("container-veth", pluginName, "CONFIG_VETH", "veth", "container instance network", containerInstanceListInUse("network"))
	kernelcap.MustRegisterModule("container-tables", pluginName, "CONFIG_NF_TABLES", "nf_tables", natLeaf, containerNATInUse)
	kernelcap.MustRegisterModule("container-nat", pluginName, "CONFIG_NF_NAT", "nf_nat", natLeaf, containerNATInUse)
	kernelcap.MustRegisterModule("container-chain-nat", pluginName, "CONFIG_NFT_NAT", "nft_chain_nat", natLeaf, containerNATInUse)
	kernelcap.MustRegisterModule("container-masquerade", pluginName, "CONFIG_NFT_MASQ", "nft_masq", netLeaf+" masquerade", containerMasqueradeInUse)
	kernelcap.MustRegisterModule("container-dnat", pluginName, "CONFIG_NFT_NAT", "nft_nat", "container instance port", containerInstanceListInUse("port"))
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
	return func(tree *config.Tree) bool {
		root := tree.GetContainerPath(configRoot)
		if root == nil {
			return false
		}
		networks := root.GetList("network")
		for _, network := range networks {
			if enabled, _ := network.Get("masquerade"); enabled != boolFalse && networkHasFamily(network, ipv4) {
				return true
			}
		}
		for _, instance := range root.GetList(listInstance) {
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
