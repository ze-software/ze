//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: tunnel_linux.go -- netlink devices for each encapsulation

package ifacenetlink

import (
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// The netlink link types (IFLA_INFO_KIND) of the dummy and veth kinds, which
// are also their configuration list names and kernel module names, as
// linkTypeBridge is for bridges.
const (
	linkTypeDummy = "dummy"
	linkTypeVeth  = "veth"
)

func init() {
	for _, driver := range []kernelcap.Capability{ //nolint:gocritic // rangeValCopy: runs once at init; the literal stays in the range clause, where the enumeration gate reads it as the declaration of these doctor codes
		{
			Subsystem: "iface-dummy", Component: kernelcapComponent, Kernel: "CONFIG_DUMMY", Modules: []string{linkTypeDummy},
			ConfigLeaf: "interface dummy", InUse: interfaceKindInUse(linkTypeDummy),
			CodeAbsent: "doctor-iface-dummy-unavailable", CodeUnknown: "doctor-iface-dummy-unknown",
		},
		{
			Subsystem: "iface-veth", Component: kernelcapComponent, Kernel: "CONFIG_VETH", Modules: []string{linkTypeVeth},
			ConfigLeaf: "interface veth or cross-connect", InUse: vethInUse,
			CodeAbsent: "doctor-iface-veth-unavailable", CodeUnknown: "doctor-iface-veth-unknown",
		},
		{
			Subsystem: "iface-bridge", Component: kernelcapComponent, Kernel: "CONFIG_BRIDGE", Modules: []string{linkTypeBridge},
			ConfigLeaf: "interface bridge", InUse: interfaceKindInUse(linkTypeBridge),
			CodeAbsent: "doctor-iface-bridge-unavailable", CodeUnknown: "doctor-iface-bridge-unknown",
		},
		{
			Subsystem: "iface-vlan", Component: kernelcapComponent, Kernel: "CONFIG_VLAN_8021Q", Modules: []string{"8021q"},
			ConfigLeaf: "interface unit vlan-id", InUse: vlanInUse,
			CodeAbsent: "doctor-iface-vlan-unavailable", CodeUnknown: "doctor-iface-vlan-unknown",
		},
		{
			Subsystem: "iface-gre", Component: kernelcapComponent, Kernel: "CONFIG_NET_IPGRE", Modules: []string{"ip_gre"},
			ConfigLeaf: "interface tunnel encapsulation gre or gretap", InUse: tunnelInUse("gre", "gretap"),
			CodeAbsent: "doctor-iface-gre-unavailable", CodeUnknown: "doctor-iface-gre-unknown",
		},
		{
			Subsystem: "iface-ip6gre", Component: kernelcapComponent, Kernel: "CONFIG_IPV6_GRE", Modules: []string{"ip6_gre"},
			ConfigLeaf: "interface tunnel encapsulation ip6gre or ip6gretap", InUse: tunnelInUse("ip6gre", "ip6gretap"),
			CodeAbsent: "doctor-iface-ip6gre-unavailable", CodeUnknown: "doctor-iface-ip6gre-unknown",
		},
		{
			Subsystem: "iface-ipip", Component: kernelcapComponent, Kernel: "CONFIG_NET_IPIP", Modules: []string{"ipip"},
			ConfigLeaf: "interface tunnel encapsulation ipip", InUse: tunnelInUse("ipip"),
			CodeAbsent: "doctor-iface-ipip-unavailable", CodeUnknown: "doctor-iface-ipip-unknown",
		},
		{
			Subsystem: "iface-sit", Component: kernelcapComponent, Kernel: "CONFIG_IPV6_SIT", Modules: []string{"sit"},
			ConfigLeaf: "interface tunnel encapsulation sit", InUse: tunnelInUse("sit"),
			CodeAbsent: "doctor-iface-sit-unavailable", CodeUnknown: "doctor-iface-sit-unknown",
		},
		{
			Subsystem: "iface-ip6tnl", Component: kernelcapComponent, Kernel: "CONFIG_IPV6_TUNNEL", Modules: []string{"ip6_tunnel"},
			ConfigLeaf: "interface tunnel encapsulation ip6tnl or ipip6", InUse: tunnelInUse("ip6tnl", "ipip6"),
			CodeAbsent: "doctor-iface-ip6tnl-unavailable", CodeUnknown: "doctor-iface-ip6tnl-unknown",
		},
		{
			Subsystem: "iface-vxlan", Component: kernelcapComponent, Kernel: "CONFIG_VXLAN", Modules: []string{"vxlan"},
			ConfigLeaf: "interface tunnel encapsulation vxlan", InUse: tunnelInUse("vxlan"),
			CodeAbsent: "doctor-iface-vxlan-unavailable", CodeUnknown: "doctor-iface-vxlan-unknown",
		},
		{
			Subsystem: "iface-vrf", Component: kernelcapComponent, Kernel: "CONFIG_NET_VRF", Modules: []string{"vrf"},
			ConfigLeaf: "network instance", InUse: networkInstanceInUse,
			CodeAbsent: "doctor-iface-vrf-unavailable", CodeUnknown: "doctor-iface-vrf-unknown",
		},
	} {
		kernelcap.MustRegisterModule(driver)
	}
}

// networkInstanceInUse reports whether tree declares a named network instance
// on the kernel backend. Each one is a Linux VRF device. A config with no
// `interface` block has the kernel backend, and an empty `network` block
// declares no instance.
func networkInstanceInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	if block := tree.GetContainer("interface"); block != nil {
		if backend, set := block.Get("backend"); set && backend != backendName {
			return false
		}
	}
	network := tree.GetContainer("network")
	if network == nil {
		return false
	}
	return len(network.GetList("instance")) > 0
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

// vethInUse reports whether tree asks for a veth pair: a veth, or the two ports of
// a cross-connect.
func vethInUse(tree *config.Tree) bool {
	return interfaceKindInUse(linkTypeVeth)(tree) || interfaceKindInUse("cross-connect")(tree)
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
	for _, entry := range config.AllInterfaceEntries(block) {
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
	return false
}
