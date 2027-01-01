// Design: docs/architecture/mrt.md -- RIB snapshot bridge for MRT TABLE_DUMP_V2
// Related: rib_mrt.go -- dumpRIBForMRT, the walk and the later attribute read

package rib

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/family"
)

// mrtDumpAttrsFrom returns the attributes of a route whose AS_PATH is one
// AS_SEQUENCE of AS 65001 then AS 65000+last, and whose NEXT_HOP ends in last.
func mrtDumpAttrsFrom(last byte) []byte {
	return []byte{
		0x40, 1, 1, 0, // ORIGIN IGP
		0x40, 2, 10, 2, 2, 0, 0, 0xfd, 0xe9, 0, 0, 0xfd, 0xe8 + last, // AS_PATH
		0x40, 3, 4, 192, 0, 2, last, // NEXT_HOP
	}
}

// TestMRTDumpKeepsTheAttributesOfARouteWithdrawnDuringIt withdraws every
// route, and announces others in their place, after the dump has walked the
// family and before it has read the attributes of the later routes.
//
// VALIDATES: each record of the dump carries the attributes its route had when
// the dump walked the family.
// PREVENTS: a dump that holds attribute references the RIB has released, and so
// writes a withdrawn route with the attributes of a newer one, or leaves it out.
func TestMRTDumpKeepsTheAttributesOfARouteWithdrawnDuringIt(t *testing.T) {
	const routes = 8
	r := newTestRIBManager(t)
	peerRIB := addMRTDumpPeer(t, r, 10, "192.0.2.10")
	want := map[byte][]byte{}
	for i := byte(1); i <= routes; i++ {
		peerRIB.Insert(family.IPv4Unicast, mrtDumpAttrsFrom(i), []byte{24, 203, 0, i})
		want[i] = mrtDumpAttrsFrom(i)
	}

	got := map[byte][]byte{}
	r.dumpRIBForMRT(registry.RIBDumpVisitor{
		OnPeer: func(string, uint32, [4]byte, bool) uint16 { return 0 },
		OnRoute: func(_, _, _ uint16, _ uint8, prefix, attrs []byte) {
			if len(got) == 0 {
				var later []storage.RouteEntry
				for i := byte(1); i <= routes; i++ {
					nlri := []byte{24, 203, 0, i}
					stored, found := peerRIB.Lookup(family.IPv4Unicast, nlri)
					require.True(t, found)
					if i != prefix[2] { // the dump has read that one already
						later = append(later, stored)
					}
					require.True(t, peerRIB.Remove(family.IPv4Unicast, nlri))
				}
				for i := range later {
					requireStillHeld(t, &later[i], "the dump")
				}
				for i := byte(1); i <= routes; i++ {
					peerRIB.Insert(family.IPv4Unicast, mrtDumpAttrsFrom(routes+i), []byte{24, 198, 51, i})
				}
			}
			got[prefix[2]] = append([]byte(nil), attrs...)
		},
	})

	require.Equal(t, want, got)
}
