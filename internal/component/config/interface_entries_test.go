// Design: docs/architecture/iface/logical-name-resolution.md -- the interface names an entry declares

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/iface/ifacekind"
)

// portEntriesTree answers a config with the dummy lo1 and the cross-connect rb, whose
// port rb-red has an address on its untagged unit and one on a VLAN.
func portEntriesTree(t *testing.T) *Tree {
	t.Helper()
	// The interface component registers the kind, and this binary may not link it.
	if err := ifacekind.Register("cross-connect", ifacekind.Names{PortList: "port"}); err != nil {
		require.ErrorIs(t, err, ifacekind.ErrRegistered)
	}
	tree := NewTree()
	block := tree.GetOrCreateContainer("interface")
	block.AddListEntry("dummy", "lo1", NewTree())

	red := NewTree()
	untagged := NewTree()
	untagged.GetOrCreateContainer("ipv4").SetSlice("address", []string{"192.0.2.1/30"})
	red.AddListEntry("unit", "0", untagged)
	tagged := NewTree()
	tagged.Set("vlan-id", "100")
	tagged.GetOrCreateContainer("ipv6").SetSlice("address", []string{"2001:db8::1/64"})
	red.AddListEntry("unit", "100", tagged)

	pair := NewTree()
	pair.Set("mtu", "9000")
	pair.AddListEntry("port", "rb-red", red)
	pair.AddListEntry("port", "rb-blue", NewTree())
	block.AddListEntry("cross-connect", "rb", pair)
	return tree
}

// VALIDATES: spec-vrf-3-linux-instances AC-15: the interfaces of a cross-connect are
// its two ports, each with its own units and with the pair as its Entry. The entry of
// any other kind is one interface, and is its own Entry.
// PREVENTS: a reader that looks for units on the pair, which has none, and one that
// loses the MTU, which only the pair has.
//
// MUTATION: make InterfaceEntries ignore PortList, and it answers rb. Give a port its
// own Value as Entry, and the mtu is not found.
func TestInterfaceEntriesOfACrossConnect(t *testing.T) {
	block := portEntriesTree(t).GetContainer("interface")

	ports := InterfaceEntries(block, "cross-connect")
	require.Len(t, ports, 2)
	assert.Equal(t, []string{"rb-red", "rb-blue"}, []string{ports[0].Name, ports[1].Name})
	assert.Len(t, ports[0].Value.GetListOrdered("unit"), 2)
	assert.Empty(t, ports[1].Value.GetListOrdered("unit"))
	for _, port := range ports {
		mtu, set := port.Entry.Get("mtu")
		assert.True(t, set, port.Name)
		assert.Equal(t, "9000", mtu, port.Name)
	}

	dummies := InterfaceEntries(block, "dummy")
	require.Len(t, dummies, 1)
	assert.Equal(t, "lo1", dummies[0].Name)
	assert.Same(t, dummies[0].Value, dummies[0].Entry)

	var names []string
	for _, entry := range AllInterfaceEntries(block) {
		names = append(names, entry.Name)
	}
	assert.ElementsMatch(t, []string{"lo1", "rb-red", "rb-blue"}, names)
	assert.Empty(t, AllInterfaceEntries(nil))
}

// VALIDATES: spec-vrf-3-linux-instances AC-15: the config graph has each address of a
// port, one on a VLAN unit included, under the name of the port, and a BGP peer that
// uses the address is linked to it.
// PREVENTS: a peer whose local address is on a port and that the graph shows with none.
//
// MUTATION: make addAddressNodes read the units of each list entry in place of
// AllInterfaceEntries, and each assertion fails.
func TestGraphHasTheAddressesOfAPort(t *testing.T) {
	tree := portEntriesTree(t)
	peer := NewTree()
	peer.GetOrCreateContainer("connection").GetOrCreateContainer("local").Set("ip", "192.0.2.1")
	tree.GetOrCreateContainer("bgp").AddListEntry("peer", "upstream1", peer)

	g := BuildGraph(tree, graphTestSchema(t))

	assert.NotNil(t, findNode(g, "address/rb-red/192.0.2.1/30"))
	assert.NotNil(t, findNode(g, "address/rb-red/2001:db8::1/64"))
	assert.True(t, hasEdge(g, "section/interface", "address/rb-red/192.0.2.1/30", EdgeContains))
	assert.True(t, hasEdge(g, "peer/upstream1", "address/rb-red/192.0.2.1/30", EdgeUsesAddress))
}
