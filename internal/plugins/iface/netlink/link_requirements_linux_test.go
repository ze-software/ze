//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier

package ifacenetlink

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// VALIDATES: each configured link requires exactly its own driver. Both
// families of Ethernet tunnels also support tagged units.
// PREVENTS: requiring every tunnel driver on a router with a single tunnel,
// or silently omitting one of the encapsulation choices that share a driver.
func TestLinkDriverRequirements(t *testing.T) {
	for _, tc := range []struct {
		kind, encap, module, symbol string
	}{
		{"dummy", "", "dummy", "CONFIG_DUMMY"},
		{"bridge", "", "bridge", "CONFIG_BRIDGE"},
		{"veth", "", "veth", "CONFIG_VETH"},
		{"cross-connect", "", "veth", "CONFIG_VETH"},
		{"tunnel", "gre", "ip_gre", "CONFIG_NET_IPGRE"},
		{"tunnel", "gretap", "ip_gre", "CONFIG_NET_IPGRE"},
		{"tunnel", "ip6gre", "ip6_gre", "CONFIG_IPV6_GRE"},
		{"tunnel", "ip6gretap", "ip6_gre", "CONFIG_IPV6_GRE"},
		{"tunnel", "ipip", "ipip", "CONFIG_NET_IPIP"},
		{"tunnel", "sit", "sit", "CONFIG_IPV6_SIT"},
		{"tunnel", "ip6tnl", "ip6_tunnel", "CONFIG_IPV6_TUNNEL"},
		{"tunnel", "ipip6", "ip6_tunnel", "CONFIG_IPV6_TUNNEL"},
		{"tunnel", "vxlan", "vxlan", "CONFIG_VXLAN"},
		{"ethernet", "", "8021q", "CONFIG_VLAN_8021Q"},
	} {
		t.Run(tc.kind+"/"+tc.encap, func(t *testing.T) {
			tree := config.NewTree()
			block := tree.GetOrCreateContainer("interface")
			entry := config.NewTree()
			block.AddListEntry(tc.kind, "edge", entry)
			if tc.encap != "" {
				entry.GetOrCreateContainer("encapsulation").GetOrCreateContainer(tc.encap)
			}
			if tc.kind == "ethernet" {
				unit := config.NewTree()
				entry.AddListEntry("unit", "100", unit)
				require.Empty(t, linkDriverSymbols(tree))
				unit.Set("vlan-id", "200")
			}
			require.Equal(t, map[string]string{tc.module: tc.symbol}, linkDriverSymbols(tree))
			if tc.encap == "gretap" || tc.encap == "ip6gretap" {
				unit := config.NewTree()
				unit.Set("vlan-id", "7")
				entry.AddListEntry("unit", "0", unit)
				require.Equal(t, map[string]string{tc.module: tc.symbol, "8021q": "CONFIG_VLAN_8021Q"}, linkDriverSymbols(tree))
			}
			block.Set("backend", "vpp")
			require.Empty(t, linkDriverSymbols(tree))
		})
	}
}

// VALIDATES: AC-9, the declaration: a named network instance requires the VRF
// driver, with an interface block and with none.
// PREVENTS: a kernel without VRF support that is asked for an instance device,
// and one that refuses a config with no instance.
func TestNetworkInstanceNeedsVRFDriver(t *testing.T) {
	tree := config.NewTree()
	require.Empty(t, linkDriverSymbols(tree))
	network := tree.GetOrCreateContainer("network")
	require.Empty(t, linkDriverSymbols(tree), "an empty network block declares no instance")
	network.AddListEntry("instance", "red", config.NewTree())
	vrf := map[string]string{"vrf": "CONFIG_NET_VRF"}
	require.Equal(t, vrf, linkDriverSymbols(tree))
	block := tree.GetOrCreateContainer("interface")
	require.Equal(t, vrf, linkDriverSymbols(tree))
	block.Set("backend", backendName)
	require.Equal(t, vrf, linkDriverSymbols(tree))
	block.Set("backend", "vpp")
	require.Empty(t, linkDriverSymbols(tree))
}

func linkDriverSymbols(tree *config.Tree) map[string]string {
	wanted := map[string]string{}
	capabilities := kernelcap.Capabilities()
	for i := range capabilities {
		c := &capabilities[i]
		if c.Component == kernelcapComponent && c.InUse(tree) {
			for _, mod := range c.Modules {
				wanted[mod] = c.Kernel
			}
		}
	}
	return wanted
}

// VALIDATES: the registered driver checks have operator explanations.
// PREVENTS: doctor emitting codes that show diagnostic cannot explain.
func TestLinkDriverDiagnostics(t *testing.T) {
	capabilities := kernelcap.Capabilities()
	for i := range capabilities {
		c := &capabilities[i]
		if c.Component == kernelcapComponent {
			require.NotNil(t, diagnostic.Lookup(c.CodeAbsent))
			require.NotNil(t, diagnostic.Lookup(c.CodeUnknown))
		}
	}
}
