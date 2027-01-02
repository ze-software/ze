// RFC: standards/rfc/short/rfc4760.md -- the attributes an MP_REACH_NLRI UPDATE must carry (Section 3)
// Related: commit.go -- packAttributesWithASPath, which fills in what the route does not state

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// commitLocalAS is the local AS of the sessions below.
const commitLocalAS uint32 = 65000

// commitSessions are the two kinds of session RFC 4760 Section 3 names. A peer in
// the local AS is internal.
var commitSessions = []struct {
	name   string
	peerAS uint32
}{
	{name: "ebgp", peerAS: 65001},
	{name: "ibgp", peerAS: commitLocalAS},
}

// commitRoute is what one IPv6 route states, and the value octets it must leave with.
type commitRoute struct {
	name   string
	attrs  []attribute.Attribute
	asPath *attribute.ASPath

	wantOrigin     []byte
	wantASPathEBGP []byte
	wantASPathIBGP []byte
	wantLocalPref  []byte // on iBGP; no route carries one on eBGP
}

// commitRoutes holds a route that states nothing and one that states all three
// attributes, each with another value than the one Ze adds.
var commitRoutes = []commitRoute{
	{
		name:           "bare",
		wantOrigin:     []byte{byte(attribute.OriginIGP)},
		wantASPathEBGP: []byte{2, 1, 0, 0, 0xfd, 0xe8}, // AS_SEQUENCE 65000
		wantASPathIBGP: []byte{},                       // present and empty
		wantLocalPref:  []byte{0, 0, 0, 100},
	},
	{
		name:  "stated",
		attrs: []attribute.Attribute{attribute.OriginIncomplete, attribute.LocalPref(250)},
		asPath: &attribute.ASPath{Segments: []attribute.ASPathSegment{
			{Type: attribute.ASSequence, ASNs: []uint32{64500, 64501}},
		}},
		wantOrigin: []byte{byte(attribute.OriginIncomplete)},
		// AS_SEQUENCE 65000 64500 64501.
		wantASPathEBGP: []byte{2, 3, 0, 0, 0xfd, 0xe8, 0, 0, 0xfb, 0xf4, 0, 0, 0xfb, 0xf5},
		// AS_SEQUENCE 64500 64501.
		wantASPathIBGP: []byte{2, 2, 0, 0, 0xfb, 0xf4, 0, 0, 0xfb, 0xf5},
		wantLocalPref:  []byte{0, 0, 0, 250},
	},
}

// commit sends the route through Commit, with grouping on as a named commit has it.
// It returns the path attributes of the one UPDATE the sender received, after it
// checked that they hold the route in one MP_REACH_NLRI and that the NLRI field is
// empty.
func (r *commitRoute) commit(t *testing.T, peerAS uint32) []byte {
	t.Helper()
	sender := &mockUpdateSender{}
	service := NewCommitService(sender, testContext(commitLocalAS, peerAS, true), true)
	route := NewRouteWithASPath(newIPv6NLRI("2001:db8:1::/48"), netip.MustParseAddr("2001:db8::1"), r.attrs, r.asPath)

	_, err := service.Commit([]*Route{route}, CommitOptions{})
	require.NoError(t, err)
	require.Len(t, sender.updates, 1)
	require.Empty(t, sender.updates[0].NLRI, "the route is in the NLRI field")

	block := sender.updates[0].PathAttributes
	require.Equal(t, []byte{
		0x00, 0x02, // AFI: IPv6
		0x01,                                                          // SAFI: unicast
		0x10,                                                          // Length of Next Hop Network Address
		0x20, 0x01, 0x0d, 0xb8, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0x01, // 2001:db8::1
		0x00,                                     // Reserved
		0x30, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01, // NLRI: 2001:db8:1::/48
	}, soleAttrOnTheWire(t, block, attribute.AttrMPReachNLRI, "MP_REACH_NLRI"), "MP_REACH_NLRI value")
	return block
}

// soleAttrOnTheWire returns the value of an attribute that block must hold exactly once.
func soleAttrOnTheWire(t *testing.T, block []byte, code attribute.AttributeCode, name string) []byte {
	t.Helper()
	value, found := attrsOnTheWire(t, block)[byte(code)]
	require.True(t, found, "%s is missing", name)

	count := 0
	attrs := attribute.NewAttrIterator(block)
	for typeCode, _, _, ok := attrs.Next(); ok; typeCode, _, _, ok = attrs.Next() {
		if typeCode == code {
			count++
		}
	}
	require.Equal(t, 1, count, "%s appears more than once", name)
	return value
}

// TestRFC4760CommitCarriesOriginAndASPath proves that a named commit adds the ORIGIN
// and the AS_PATH an MP_REACH_NLRI UPDATE must carry when the route states neither,
// and only then.
//
// VALIDATES: an IPv6 route with no attributes, and one that states ORIGIN and an AS
// path, each through CommitService.Commit to an external and to an internal peer. Each
// UPDATE holds both attributes once: the defaults for the first route, and the stated
// values for the second.
// PREVENTS: a commit rail that writes only the attributes the route states, which
// sends the peer an MP_REACH_NLRI UPDATE without its mandatory attributes, and one that
// writes its defaults over what the route states.
//
// RFC requirement: RFC4760-3-3 negative -- an IPv6 route that states no ORIGIN and no AS
// path still leaves CommitService.Commit, toward an external and toward an internal peer,
// as an MP_REACH_NLRI UPDATE carrying each once: ORIGIN IGP, and an AS_PATH that is one
// AS_SEQUENCE of the local AS 65000 on eBGP and empty on iBGP. The same prefix with ORIGIN
// INCOMPLETE and the AS path 64500 64501 stated leaves with those values, its AS path behind
// 65000 on eBGP and unchanged on iBGP.
func TestRFC4760CommitCarriesOriginAndASPath(t *testing.T) {
	for i := range commitRoutes {
		route := &commitRoutes[i]
		for _, session := range commitSessions {
			t.Run(route.name+"/"+session.name, func(t *testing.T) {
				block := route.commit(t, session.peerAS)

				origin := soleAttrOnTheWire(t, block, attribute.AttrOrigin, "ORIGIN")
				require.Equal(t, route.wantOrigin, origin, "ORIGIN value")

				want := route.wantASPathEBGP
				if session.peerAS == commitLocalAS {
					want = route.wantASPathIBGP
				}
				asPath := soleAttrOnTheWire(t, block, attribute.AttrASPath, "AS_PATH")
				require.Equal(t, want, asPath, "AS_PATH value")
			})
		}
	}
}

// TestRFC4760CommitCarriesLocalPrefTowardInternalPeer proves that a named commit adds
// LOCAL_PREF toward an internal peer when the route states none, and sends LOCAL_PREF
// to no external peer.
//
// VALIDATES: an IPv6 route with no attributes, and one that states LOCAL_PREF 250, each
// through CommitService.Commit. The UPDATE for an internal peer holds LOCAL_PREF once,
// 100 for the first route and 250 for the second. The UPDATE for an external peer holds
// none for either.
// PREVENTS: a commit rail that sends LOCAL_PREF only when the route states one, one that
// sends its default over a stated value, and one that sends either to an external peer.
//
// RFC requirement: RFC4760-3-4 negative -- an IPv6 route that states no LOCAL_PREF still
// leaves CommitService.Commit toward an internal peer as an MP_REACH_NLRI UPDATE carrying
// LOCAL_PREF 100 once, and the same prefix with LOCAL_PREF 250 stated carries 250 there.
// Toward an external peer neither UPDATE carries LOCAL_PREF.
func TestRFC4760CommitCarriesLocalPrefTowardInternalPeer(t *testing.T) {
	for i := range commitRoutes {
		route := &commitRoutes[i]
		for _, session := range commitSessions {
			t.Run(route.name+"/"+session.name, func(t *testing.T) {
				block := route.commit(t, session.peerAS)
				if session.peerAS != commitLocalAS {
					localPref, found := attrsOnTheWire(t, block)[byte(attribute.AttrLocalPref)]
					require.False(t, found, "LOCAL_PREF %x is present on eBGP", localPref)
					return
				}
				localPref := soleAttrOnTheWire(t, block, attribute.AttrLocalPref, "LOCAL_PREF")
				require.Equal(t, route.wantLocalPref, localPref, "LOCAL_PREF value")
			})
		}
	}
}
