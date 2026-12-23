// VALIDATES: a path that discards is no member of an equal-cost forwarding
// group, on either side, although it names a next hop.
// PREVENTS: a BGP aggregate, which discards locally and keeps the NEXT_HOP it
// advertises, handing that hop out as an equal-cost member of a route another
// path won at the same distance and metric (RFC 9774 Section 6.3).

package locrib

import (
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/routetype"
)

func TestLocRIBForwardingMembersLeaveOutADiscard(t *testing.T) {
	for name, tc := range map[string]struct {
		winner, loser routetype.Type
		protocol      string
	}{
		"same source, the loser discards":  {winner: 0, loser: routetype.Blackhole, protocol: "bgp"},
		"same source, the winner discards": {winner: routetype.Blackhole, loser: 0, protocol: "bgp"},
		"other source, the loser discards": {winner: 0, loser: routetype.Blackhole, protocol: "static"},
	} {
		t.Run(name, func(t *testing.T) {
			rib := NewRIB()
			prefix := netip.MustParsePrefix("198.18.242.0/24")
			winner := forwardingCandidate("bgp", "", 0)
			winner.NextHop = netip.MustParseAddr("192.0.2.1")
			winner.RouteType = tc.winner
			loser := forwardingCandidate(tc.protocol, "", 1)
			loser.NextHop = netip.MustParseAddr("192.0.2.2")
			loser.RouteType = tc.loser
			rib.Insert(family.IPv4Unicast, prefix, winner)
			rib.Insert(family.IPv4Unicast, prefix, loser)

			rib.Inspect(family.IPv4Unicast, prefix, func(group PathGroup) {
				if len(group.Paths) != 2 {
					t.Fatalf("the group holds %d paths, want both", len(group.Paths))
				}
				for i := range group.Paths {
					best := group.Paths[i]
					if members := group.ForwardingMembers(best); len(members) != 0 {
						t.Errorf("forwarding members of %v beside a discard: %+v", best.NextHop, members)
					}
					if siblings := group.ECMPMembers(best); len(siblings) != 0 {
						t.Errorf("ECMP members of %v beside a discard: %+v", best.NextHop, siblings)
					}
				}
			})
		})
	}
}
