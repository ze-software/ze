// VALIDATES: Table.NextHopFromAddress -- a numbered Router-LSA link (RFC 2328 Section
// 12.4.1.1 Link Data) resolves to the Full adjacency on the interface that holds that
// address, for the asked area, router and neighbor.
// PREVENTS: a next hop taken from another interface, from an adjacency that is not
// Full, or from a virtual link's synthetic interface.
package neighbor

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// addAdjacency configures one interface and puts peer on it in the given state.
func addAdjacency(tbl *Table, cfg InterfaceConfig, peer types.RouterID, addr string, st state) {
	tbl.ConfigureInterface(cfg)
	tbl.neighbors[tableKey{iface: cfg.Name, router: peer}] = &Neighbor{
		InterfaceName: cfg.Name, AreaID: cfg.AreaID, RouterID: peer, Address: netip.MustParseAddr(addr), State: st,
	}
}

func TestNextHopFromAddress(t *testing.T) {
	tbl, base := testTable(t, types.NetworkPointToMultipoint)
	peer := rid(t, "2.2.2.2")
	on := func(name, network string, local [4]byte) InterfaceConfig {
		cfg := base
		cfg.Name, cfg.NetworkType, cfg.InterfaceAddress = name, network, local
		return cfg
	}
	local1, local2, local3 := [4]byte{10, 111, 0, 2}, [4]byte{10, 112, 0, 2}, [4]byte{10, 113, 0, 2}
	transit, shared := [4]byte{10, 114, 0, 2}, [4]byte{10, 115, 0, 2}
	addAdjacency(tbl, on("eth1", types.NetworkPointToMultipoint, local1), peer, "10.111.0.3", stateFull)
	addAdjacency(tbl, on("eth2", types.NetworkPointToMultipoint, local2), peer, "10.112.0.3", stateFull)
	addAdjacency(tbl, on("eth3", types.NetworkPointToMultipoint, local3), peer, "10.113.0.3", stateExchange)
	addAdjacency(tbl, on("vlink0", types.NetworkVirtual, transit), peer, "10.114.0.3", stateFull)
	addAdjacency(tbl, on("eth6", types.NetworkPointToMultipoint, shared), peer, "10.115.0.6", stateFull)
	addAdjacency(tbl, on("eth5", types.NetworkPointToMultipoint, shared), peer, "10.115.0.5", stateFull)
	addAdjacency(tbl, on("eth4", types.NetworkPointToMultipoint, shared), peer, "10.115.0.4", stateExchange)

	cases := []struct {
		name  string
		area  types.AreaID
		root  types.RouterID
		local [4]byte
		id    types.RouterID
		addr  string // "" when no adjacency answers
		iface string
	}{
		{"first link", base.AreaID, base.RouterID, local1, peer, "10.111.0.3", "eth1"},
		{"second link", base.AreaID, base.RouterID, local2, peer, "10.112.0.3", "eth2"},
		{"adjacency not Full", base.AreaID, base.RouterID, local3, peer, "", ""},
		{"virtual link", base.AreaID, base.RouterID, transit, peer, "", ""},
		{"one address on three interfaces", base.AreaID, base.RouterID, shared, peer, "10.115.0.5", "eth5"},
		{"address of no interface", base.AreaID, base.RouterID, [4]byte{10, 116, 0, 2}, peer, "", ""},
		{"another area", area(t, "0.0.0.1"), base.RouterID, local1, peer, "", ""},
		{"another root router", base.AreaID, peer, local1, peer, "", ""},
		{"another neighbor", base.AreaID, base.RouterID, local1, rid(t, "3.3.3.3"), "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr, iface, ok := tbl.NextHopFromAddress(tc.area, tc.root, tc.local, tc.id)
			if ok != (tc.addr != "") {
				t.Fatalf("resolved = %v (%s on %q), want %q", ok, addr, iface, tc.addr)
			}
			if !ok {
				return
			}
			if addr != netip.MustParseAddr(tc.addr) || iface != tc.iface {
				t.Fatalf("next hop = %s on %s, want %s on %s", addr, iface, tc.addr, tc.iface)
			}
		})
	}
}
