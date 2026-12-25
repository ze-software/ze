// Design: docs/architecture/cli/command-namespacing.md -- the addresses a feature gives an interface
// Related: register_interface_use.go -- the registration this file judges

package vrrp

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
)

// VALIDATES: spec-bgp-local-address-lifecycle AC-3: VRRP states each
// virtual-address of both families with the interface and the unit it is on and
// the path of its group, a VLAN unit included, and it does so by registration. A
// group with no address states none.
// PREVENTS: a commit that takes a virtual address away from a BGP peer because
// nothing says that the router had it.
//
// MUTATION: remove the call of RegisterAddressSource from init, and no holder is
// found. In virtualAddressValues use group.device as Interface, and the address
// of the VLAN unit has no holder.
func TestVRRPStatesItsVirtualAddresses(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewSetParser(schema).Parse(`set interface ethernet eth0 unit 0 ipv4 vrrp group web virtual-address [ 192.0.2.254 192.0.2.253 ]
set interface ethernet eth0 unit 0 ipv4 vrrp group empty vrid 9
set interface bridge br0 unit 100 vlan-id 100
set interface bridge br0 unit 100 ipv6 vrrp group lan virtual-address fe80::1`)
	require.NoError(t, err)
	root := tree.ToPluginMap()

	const web, lan = "interface ethernet eth0 unit 0 ipv4 vrrp group web", "interface bridge br0 unit 100 ipv6 vrrp group lan"
	assert.ElementsMatch(t, []ni.GivenAddress{
		{Address: netip.MustParseAddr("192.0.2.254"), Interface: "eth0", Unit: "0", Path: web},
		{Address: netip.MustParseAddr("192.0.2.253"), Interface: "eth0", Unit: "0", Path: web},
		{Address: netip.MustParseAddr("fe80::1"), Interface: "br0", Unit: "100", Path: lan},
	}, virtualAddressValues(root))

	addresses := ni.AddressesOf(ni.DefaultName, nil, root, []string{"bridge", "ethernet"})
	assert.Equal(t, []ni.AddressHolder{{Interface: "eth0", Path: web, Entry: "eth0", Unit: "0"}},
		addresses.Holders(netip.MustParseAddr("192.0.2.254")))
	assert.Equal(t, []ni.AddressHolder{{Interface: "br0.100", Path: lan, Entry: "br0", Unit: "100"}},
		addresses.Holders(netip.MustParseAddr("fe80::1")))
}
