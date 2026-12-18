// Design: docs/architecture/ospf/ospf-ext-1-opaque-framework.md -- opaque LSAs over a virtual link.
// Related: virtual_link.go -- virtualNeighbors, the neighbor list flooding reads.
// Related: rfc3623_helper_virtual_link_test.go -- helpedVirtualLink, the engine these tests use.
//
// VALIDATES: RFC 5250 Section 3.1 on an OSPFv2 virtual link. An opaque-capable far end gets the
// Type-10 LSAs of the backbone, to which the virtual link belongs (RFC 2328 Section 13.3), and
// the Type-9 LSAs of the virtual link's own interface, which is how it learns of a graceful
// restart (RFC 3623 Section 3). It never gets a Type-11 LSA or the Type-10 LSA of another area.
// PREVENTS: Traffic Engineering, Router Information, Segment Routing and Grace-LSAs that stop
// at a virtual link although its far end supports them.
package ospf

import (
	"net/netip"
	"testing"

	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// opaqueVirtualLink is a virtual link whose far end sent its Database Description packets with
// options, and the LSAs sent on it since.
func opaqueVirtualLink(t *testing.T, options types.Options) (*engine, helpedLink, map[types.LSAKey]bool) {
	t.Helper()
	e, link := helpedVirtualLink(t, false)
	e.neighbors.NeighborDown(link.name, helpedPeer)
	if reason := e.neighbors.Hello(link.hello(true, helpedRemoteID)); reason != "" {
		t.Fatalf("Hello: %s", reason)
	}
	for _, dd := range []packet.DBDesc{
		{InterfaceMTU: 1500, Options: options, Flags: packet.DDFlagInit | packet.DDFlagMore | packet.DDFlagMaster, DDSequence: 7},
		{InterfaceMTU: 1500, Options: options, Flags: packet.DDFlagMaster, DDSequence: 8},
	} {
		if reason := e.neighbors.HandleDBDesc(link.name, helpedPeer, dd); reason != "" {
			t.Fatalf("Database Description: %s", reason)
		}
	}
	if got := link.state(e); got != neighborStateFull {
		t.Fatalf("the far end is %s, want Full; the setup is void", got)
	}
	sent := make(map[types.LSAKey]bool)
	e.lsdb.SetTx(func(iface string, _ netip.Addr, payload []byte) error {
		if iface != link.name {
			return nil
		}
		p, err := packet.DecodePacket(payload)
		if err != nil {
			return err
		}
		if p.LSUpdate != nil {
			for _, lsa := range p.LSUpdate.LSAs {
				sent[lsa.Header.Key()] = true
			}
		}
		return nil
	})
	return e, link, sent
}

// requireOpaqueOnVirtualLink originates one opaque LSA and fails unless it is both sent on the
// virtual link and on the far end's retransmission list, or neither when want is false.
func requireOpaqueOnVirtualLink(t *testing.T, e *engine, link helpedLink, sent map[types.LSAKey]bool, scope types.LSType, area types.AreaID, want bool) {
	t.Helper()
	in := ospflsdb.OpaqueOriginateInput{
		Router: helpedSelf, OpaqueType: 250, OpaqueID: uint32(area[3]), Scope: scope, Area: area,
		Options: types.OptionO, Body: []byte{1, 2, 3, 4},
	}
	if scope == types.LSTypeOpaqueLink {
		in.Interface = link.name
	}
	h, ok := e.lsdb.OriginateOpaque(in)
	if !ok {
		t.Fatalf("Type-%d opaque LSA of area %s was not originated; the setup is void", scope, area)
	}
	if got := sent[h.Key()]; got != want {
		t.Errorf("Type-%d opaque LSA of area %s sent on the virtual link = %v, want %v", scope, area, got, want)
	}
	pending := e.lsdb.RetransmitPending(ospflsdb.NeighborKey{Interface: link.name, RouterID: helpedPeer}, h.Key())
	if pending != want {
		t.Errorf("Type-%d opaque LSA of area %s on the far end's retransmission list = %v, want %v", scope, area, pending, want)
	}
}

// RFC requirement: RFC5250-3.1-4 positive -- a Type-10 LSA of the backbone and a Type-9 LSA of
// the virtual link's interface are sent on an OSPFv2 virtual link and placed on the
// retransmission list of its far end, which set the O-bit in its Database Description packets,
// while a Type-11 LSA and a Type-10 LSA of the transit area are not.
func TestRFC5250VirtualLinkFloodsOpaqueToACapableNeighbor(t *testing.T) {
	e, link, sent := opaqueVirtualLink(t, types.OptionE|types.OptionO)
	requireOpaqueOnVirtualLink(t, e, link, sent, types.LSTypeOpaqueArea, types.BackboneArea, true)
	requireOpaqueOnVirtualLink(t, e, link, sent, types.LSTypeOpaqueLink, types.BackboneArea, true)
	requireOpaqueOnVirtualLink(t, e, link, sent, types.LSTypeOpaqueArea, helpedTransit, false)
	// RFC 2328 Section 13.3 excludes virtual links for AS-external-LSAs, whose flooding scope a
	// Type-11 LSA has.
	requireOpaqueOnVirtualLink(t, e, link, sent, types.LSTypeOpaqueAS, types.BackboneArea, false)
}

// RFC requirement: RFC5250-3.1-4 negative -- when the far end of an OSPFv2 virtual link did not
// set the O-bit in its Database Description packets, neither a Type-10 LSA of the backbone nor
// a Type-9 LSA of the virtual link's interface is sent to it or placed on its retransmission
// list.
func TestRFC5250VirtualLinkKeepsOpaqueFromOtherNeighbors(t *testing.T) {
	e, link, sent := opaqueVirtualLink(t, types.OptionE)
	requireOpaqueOnVirtualLink(t, e, link, sent, types.LSTypeOpaqueArea, types.BackboneArea, false)
	requireOpaqueOnVirtualLink(t, e, link, sent, types.LSTypeOpaqueLink, types.BackboneArea, false)
}
