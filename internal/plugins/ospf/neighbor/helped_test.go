// VALIDATES: the next hop toward a neighbor this router helps restart (RFC 3623 Section 3):
// a Full adjacency answers for itself, and one that is not Full, or is gone from the table,
// answers from what was recorded when the help began.
// PREVENTS: a helped neighbor without a next hop while this router's Router-LSA still lists
// the link to it, and a recorded address that outlives the adjacency it stood in for.
package neighbor

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

func TestHelpedNeighborHasANextHop(t *testing.T) {
	const live, recorded = "198.51.100.2", "198.51.100.9"
	const liveID, recordedID, localID = 21, 29, 12
	local := [4]byte{10, 111, 0, 2}
	peer := rid(t, "2.2.2.2")
	helpedAt := func(addr string) HelpedLookup {
		return func(interfaceName string, id types.RouterID) (HelpedNeighbor, bool) {
			if interfaceName != "eth12" || id != peer {
				return HelpedNeighbor{}, false
			}
			h := HelpedNeighbor{InterfaceID: recordedID}
			if addr != "" {
				h.Address = netip.MustParseAddr(addr)
			}
			return h, true
		}
	}
	for _, tc := range []struct {
		name   string
		state  state
		absent bool // the table holds no entry for the neighbor
		helped HelpedLookup
		addr   string // "" when there is no next hop
		id     uint32 // 0 when the neighbor is not known
	}{
		{name: "Full, helped", state: stateFull, helped: helpedAt(recorded), addr: live, id: liveID},
		{name: "Init, helped", state: stateInit, helped: helpedAt(recorded), addr: recorded, id: recordedID},
		{name: "Down, helped", state: stateDown, helped: helpedAt(recorded), addr: recorded, id: recordedID},
		{name: "absent, helped", absent: true, helped: helpedAt(recorded), addr: recorded, id: recordedID},
		{name: "Init, helped with no address", state: stateInit, helped: helpedAt(""), id: recordedID},
		{name: "Init, no lookup installed", state: stateInit, id: liveID},
		{name: "absent, no lookup installed", absent: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tbl, cfg := testTable(t, types.NetworkPointToPoint)
			cfg.Name, cfg.InterfaceID, cfg.InterfaceAddress = "eth12", localID, local
			tbl.ConfigureInterface(cfg)
			if !tc.absent {
				addAdjacency(tbl, cfg, peer, live, tc.state)
				tbl.neighbors[tableKey{iface: cfg.Name, router: peer}].InterfaceID = liveID
			}
			if tc.helped != nil {
				tbl.SetHelped(tc.helped)
			}
			check := func(lookup string, addr netip.Addr, iface string, ok bool) {
				t.Helper()
				if ok != (tc.addr != "") {
					t.Fatalf("%s resolved = %v (%s on %q), want %q", lookup, ok, addr, iface, tc.addr)
				}
				if !ok {
					return
				}
				if addr != netip.MustParseAddr(tc.addr) || iface != cfg.Name {
					t.Fatalf("%s = %s on %s, want %s on %s", lookup, addr, iface, tc.addr, cfg.Name)
				}
			}
			addr, iface, ok := tbl.NextHopOnLink(cfg.AreaID, cfg.RouterID, localID, peer)
			check("NextHopOnLink", addr, iface, ok)
			addr, iface, ok = tbl.NextHopFromAddress(cfg.AreaID, cfg.RouterID, local, peer)
			check("NextHopFromAddress", addr, iface, ok)
			id, known := tbl.NeighborInterfaceID(cfg.Name, peer)
			if known != (tc.id != 0) || id != tc.id {
				t.Fatalf("NeighborInterfaceID = %d known=%v, want %d", id, known, tc.id)
			}
			if _, _, ok := tbl.NextHopOnLink(cfg.AreaID, cfg.RouterID, localID, rid(t, "3.3.3.3")); ok {
				t.Fatal("a router that is neither a neighbor nor helped has a next hop")
			}
		})
	}
}
