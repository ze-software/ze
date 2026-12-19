//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: tunnel_linux.go -- netlink devices for each encapsulation

package ifacenetlink

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

func init() {
	for _, driver := range []struct {
		name, symbol, module, leaf string
		used                       func(*config.Tree) bool
	}{
		{"dummy", "CONFIG_DUMMY", "dummy", "dummy", interfaceKindInUse("dummy")},
		{"veth", "CONFIG_VETH", "veth", "veth", interfaceKindInUse("veth")},
		{"bridge", "CONFIG_BRIDGE", "bridge", "bridge", interfaceKindInUse("bridge")},
		{"vlan", "CONFIG_VLAN_8021Q", "8021q", "unit vlan-id", vlanInUse},
		{"gre", "CONFIG_NET_IPGRE", "ip_gre", "tunnel encapsulation gre or gretap", tunnelInUse("gre", "gretap")},
		{"ip6gre", "CONFIG_IPV6_GRE", "ip6_gre", "tunnel encapsulation ip6gre or ip6gretap", tunnelInUse("ip6gre", "ip6gretap")},
		{"ipip", "CONFIG_NET_IPIP", "ipip", "tunnel encapsulation ipip", tunnelInUse("ipip")},
		{"sit", "CONFIG_IPV6_SIT", "sit", "tunnel encapsulation sit", tunnelInUse("sit")},
		{"ip6tnl", "CONFIG_IPV6_TUNNEL", "ip6_tunnel", "tunnel encapsulation ip6tnl or ipip6", tunnelInUse("ip6tnl", "ipip6")},
		{"vxlan", "CONFIG_VXLAN", "vxlan", "tunnel encapsulation vxlan", tunnelInUse("vxlan")},
	} {
		kernelcap.MustRegisterModule("iface-"+driver.name, kernelcapComponent, driver.symbol,
			driver.module, "interface "+driver.leaf, driver.used)
	}
}

// Each tunnel selects one choice under encapsulation. Two choices can share
// a driver, so select by the choice and load the driver once.
func tunnelInUse(kinds ...string) func(*config.Tree) bool {
	hasTunnels := interfaceKindInUse("tunnel")
	return func(tree *config.Tree) bool {
		if !hasTunnels(tree) {
			return false
		}
		for _, entry := range tree.GetContainer("interface").GetListOrdered("tunnel") {
			if entry.Value == nil {
				continue
			}
			encap := entry.Value.GetContainer("encapsulation")
			if encap == nil {
				continue
			}
			for _, kind := range kinds {
				if encap.GetContainer(kind) != nil {
					return true
				}
			}
		}
		return false
	}
}

// Unit numbers alone do not create tagged links.
func vlanInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	block := tree.GetContainer("interface")
	if block == nil {
		return false
	}
	if backend, set := block.Get("backend"); set && backend != backendName {
		return false
	}
	for _, kind := range block.ListNames() {
		for _, entry := range block.GetListOrdered(kind) {
			if entry.Value == nil {
				continue
			}
			for _, unit := range entry.Value.GetListOrdered("unit") {
				if unit.Value == nil {
					continue
				}
				if id, ok := unit.Value.Get("vlan-id"); ok && id != "" && id != "0" {
					return true
				}
			}
		}
	}
	return false
}
