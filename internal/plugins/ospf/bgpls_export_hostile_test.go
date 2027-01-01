// Design: docs/architecture/wire/nlri-bgpls.md -- native OSPF snapshots of LSAs a neighbor chose
// Related: bgpls_export.go -- the export these LSAs reach

package ospf

import (
	"testing"

	"github.com/ze-software/ze/internal/core/linkstateevents"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// hostileRouterLSA answers a stored Router-LSA of router 2.2.2.2 whose Link State
// ID a neighbor chose.
func hostileRouterLSA(id types.LinkStateID, body []byte) ospflsdb.NativeLSAView {
	return ospflsdb.NativeLSAView{
		Type:              types.LSTypeRouter,
		Area:              types.BackboneArea,
		LinkStateID:       id,
		AdvertisingRouter: types.RouterID{2, 2, 2, 2},
		Body:              body,
	}
}

// VALIDATES: RFC 2328 Section 12.1.4: the Link State ID of a Router-LSA is the
// originating router's Router ID. The export reads each LSA's own links, and a
// Router-LSA with another Link State ID adds nothing.
// PREVENTS: two Router-LSAs from one Advertising Router ending the daemon,
// because the export walked the links of one over the body of the other.
func TestTwoRouterLSAsOfOneRouterDoNotEndTheExport(t *testing.T) {
	empty := []byte{0, 0, 0, 0}
	withTOS := []byte{
		0, 0, 0, 1, // one link
		192, 0, 2, 0, 255, 255, 255, 0, packet.RouterLinkTypeStub, 1, 0, 10,
		8, 0, 0, 20, // its TOS metric
	}
	views := []ospflsdb.NativeLSAView{
		hostileRouterLSA(types.LinkStateID{2, 2, 2, 2}, empty),
		hostileRouterLSA(types.LinkStateID{9, 9, 9, 9}, withTOS),
	}
	area := newBGPLSArea(linkstateevents.OSPFv2, 0, 0, afIPv4Unicast)
	for i := range views {
		area.v2(&views[i], views)
	}
	if got := len(area.snapshot.Prefixes); got != 0 {
		t.Errorf("a Router-LSA with a Link State ID of its own added %d prefixes", got)
	}

	views = []ospflsdb.NativeLSAView{hostileRouterLSA(types.LinkStateID{2, 2, 2, 2}, withTOS)}
	area = newBGPLSArea(linkstateevents.OSPFv2, 0, 0, afIPv4Unicast)
	area.v2(&views[0], views)
	if len(area.snapshot.Prefixes) == 0 {
		t.Error("a valid Router-LSA with a TOS metric exported no prefix")
	}
}
