// RFC: standards/rfc/short/rfc4760.md -- the attributes an MP_REACH_NLRI UPDATE must carry (Section 3)
// Related: rfc4760_mp_reach_mandatory_send_test.go -- the same rule for BuildUnicast

package message

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// familyBuilderLocalAS is the local AS of every builder session below. No
// stated AS path holds it, so an external session must put it in front.
const familyBuilderLocalAS uint32 = 65001

// familyBuilderRoute is one route of a builder that serves another family than
// IPv6 unicast. Each builder appends ORIGIN, AS_PATH and LOCAL_PREF with lines
// of its own, so each needs a route of its own.
type familyBuilderRoute struct {
	name      string
	family    []byte // the AFI and SAFI of its MP_REACH_NLRI
	nlri      []byte // the NLRI of its MP_REACH_NLRI
	origin    attribute.Origin
	asPath    []uint32
	localPref attribute.LocalPref
	build     func(t *testing.T, ub *UpdateBuilder, route familyBuilderRoute) *Update
}

// familyBuilderRoutes holds one route for each builder. No ORIGIN is IGP and no
// LOCAL_PREF is 100, which are the values Ze sends when a route states none.
// Each NLRI, AS path and LOCAL_PREF belongs to one route alone.
var familyBuilderRoutes = []familyBuilderRoute{
	{
		name:   "BuildVPN",
		family: []byte{0, 1, 128},
		nlri: []byte{
			112,              // Length in bits: label 24, Route Distinguisher 64, prefix 24
			0x00, 0x06, 0x41, // label 100, bottom of stack
			0, 0, 0xfd, 0xe9, 0, 0, 0, 1, // Route Distinguisher 65001:1
			10, 1, 0, // 10.1.0.0/24
		},
		origin:    attribute.OriginIncomplete,
		asPath:    []uint32{64500, 64501},
		localPref: 210,
		build: func(_ *testing.T, ub *UpdateBuilder, route familyBuilderRoute) *Update {
			return ub.BuildVPN(&VPNParams{
				Prefix:             netip.MustParsePrefix("10.1.0.0/24"),
				NextHop:            netip.MustParseAddr("192.0.2.1"),
				Labels:             []uint32{100},
				RDBytes:            [8]byte{0, 0, 0xfd, 0xe9, 0, 0, 0, 1},
				Origin:             route.origin,
				ASPath:             route.asPath,
				LocalPreference:    uint32(route.localPref),
				HasLocalPreference: true,
			})
		},
	},
	{
		name:   "BuildLabeledUnicast",
		family: []byte{0, 1, 4},
		nlri: []byte{
			48,               // Length in bits: label 24, prefix 24
			0x00, 0x06, 0x41, // label 100, bottom of stack
			10, 2, 0, // 10.2.0.0/24
		},
		origin:    attribute.OriginEGP,
		asPath:    []uint32{64502},
		localPref: 220,
		build: func(_ *testing.T, ub *UpdateBuilder, route familyBuilderRoute) *Update {
			return ub.BuildLabeledUnicast(&LabeledUnicastParams{
				Prefix:             netip.MustParsePrefix("10.2.0.0/24"),
				NextHop:            netip.MustParseAddr("192.0.2.1"),
				Labels:             []uint32{100},
				Origin:             route.origin,
				ASPath:             route.asPath,
				LocalPreference:    uint32(route.localPref),
				HasLocalPreference: true,
			})
		},
	},
	{
		// The caller of BuildEVPN hands it a complete NLRI.
		name:      "BuildEVPN",
		family:    []byte{0, 25, 70},
		nlri:      testEVPNType3Bytes(makeRD(1), netip.MustParseAddr("192.0.2.1")),
		origin:    attribute.OriginIncomplete,
		asPath:    []uint32{64503, 64504, 64505},
		localPref: 230,
		build: func(t *testing.T, ub *UpdateBuilder, route familyBuilderRoute) *Update {
			t.Helper()
			update, err := ub.BuildEVPN(EVPNParams{
				NLRI:               route.nlri,
				NextHop:            netip.MustParseAddr("192.0.2.1"),
				Origin:             route.origin,
				ASPath:             route.asPath,
				LocalPreference:    uint32(route.localPref),
				HasLocalPreference: true,
				ExtCommunityBytes:  rfc7432RT,
			})
			require.NoError(t, err)
			return update
		},
	},
	{
		// An SR Policy route. The plugin rail receives the NLRI and ORIGIN as
		// complete octets, and the AS path and LOCAL_PREF as typed values.
		name:      "BuildPlugin",
		family:    []byte{0, 1, 73},
		nlri:      []byte{0x60, 0, 0, 0, 0, 0, 0, 0, 0x64, 10, 0, 0, 1},
		origin:    attribute.OriginEGP,
		asPath:    []uint32{64506, 64507},
		localPref: 240,
		build: func(_ *testing.T, ub *UpdateBuilder, route familyBuilderRoute) *Update {
			return ub.BuildPlugin(PluginParams{
				AFI:                1,
				SAFI:               73,
				NLRI:               route.nlri,
				NextHop:            netip.MustParseAddr("192.0.2.1"),
				RawAttrs:           [][]byte{{0x40, 0x01, 0x01, byte(route.origin)}},
				ASPath:             route.asPath,
				LocalPreference:    uint32(route.localPref),
				HasLocalPreference: true,
			})
		},
	},
}

// familyBuilderSessions are the two kinds of session RFC 4760 Section 3 names.
var familyBuilderSessions = []struct {
	name     string
	internal bool
}{
	{name: "ebgp", internal: false},
	{name: "ibgp", internal: true},
}

// soleFamilyAttr returns the value of an attribute that attrs must hold exactly once.
func soleFamilyAttr(t *testing.T, attrs []byte, code attribute.AttributeCode, name string) []byte {
	t.Helper()
	value, found := findPathAttr(t, attrs, code)
	require.True(t, found, "%s is missing", name)
	require.Equal(t, 1, countAttrByCode(attrs, uint8(code)), "%s appears more than once", name)
	return value
}

// announce builds the route for an external or an internal peer. It returns the
// path attributes of the UPDATE, after it checked that they hold one MP_REACH_NLRI
// with the family and the NLRI of the route, and that the NLRI field is empty.
func (r familyBuilderRoute) announce(t *testing.T, internal bool) []byte {
	t.Helper()
	update := r.build(t, NewUpdateBuilder(familyBuilderLocalAS, internal, true, false), r)
	require.NotNil(t, update, "the builder refused the route")
	require.Empty(t, update.NLRI, "the route is in the NLRI field")

	// AFI (2), SAFI (1), next hop length (1), next hop, Reserved (1), NLRI.
	value := soleFamilyAttr(t, update.PathAttributes, attribute.AttrMPReachNLRI, "MP_REACH_NLRI")
	require.Greater(t, len(value), 4, "MP_REACH_NLRI %x is too short", value)
	nlriOffset := 4 + int(value[3]) + 1
	require.Greater(t, len(value), nlriOffset, "MP_REACH_NLRI %x holds no NLRI", value)
	require.Equal(t, r.family, value[:3], "AFI and SAFI of MP_REACH_NLRI")
	require.Equal(t, r.nlri, value[nlriOffset:], "NLRI of MP_REACH_NLRI")
	return update.PathAttributes
}

// TestRFC4760FamilyBuildersCarryOriginAndASPath proves that the builders of the
// other families send the ORIGIN and the AS_PATH an MP_REACH_NLRI UPDATE must carry.
//
// VALIDATES: one route of BuildVPN, BuildLabeledUnicast, BuildEVPN and BuildPlugin
// each, with a stated ORIGIN and AS path, on eBGP and on iBGP. Each UPDATE holds both
// attributes once, and their values are compared.
// PREVENTS: a builder that leaves ORIGIN or AS_PATH out of its MP_REACH_NLRI UPDATE,
// sends a default in place of the stated value, or sends a default ORIGIN beside it,
// while BuildUnicast is right.
//
// RFC requirement: RFC4760-3-3 positive -- a VPN, a labeled unicast, an EVPN and an SR
// Policy route, built by BuildVPN, BuildLabeledUnicast, BuildEVPN and BuildPlugin, each
// leave on eBGP and on iBGP as an MP_REACH_NLRI UPDATE carrying once the ORIGIN the route
// states (INCOMPLETE or EGP) and once the AS path it states, in one AS_SEQUENCE: behind the
// local AS 65001 on eBGP and unchanged on iBGP. BuildEVPN is the builder of the command
// `ze bgp encode`; a configured EVPN route of a session goes through BuildPlugin.
func TestRFC4760FamilyBuildersCarryOriginAndASPath(t *testing.T) {
	for _, route := range familyBuilderRoutes {
		for _, session := range familyBuilderSessions {
			t.Run(route.name+"/"+session.name, func(t *testing.T) {
				attrs := route.announce(t, session.internal)

				origin := soleFamilyAttr(t, attrs, attribute.AttrOrigin, "ORIGIN")
				require.Equal(t, []byte{byte(route.origin)}, origin, "ORIGIN value")

				path, err := attribute.ParseASPath(soleFamilyAttr(t, attrs, attribute.AttrASPath, "AS_PATH"), true)
				require.NoError(t, err)
				want := route.asPath
				if !session.internal {
					want = append([]uint32{familyBuilderLocalAS}, route.asPath...)
				}
				require.Equal(t, []attribute.ASPathSegment{
					{Type: attribute.ASSequence, ASNs: want},
				}, path.Segments, "AS_PATH value")
			})
		}
	}
}

// TestRFC4760FamilyBuildersCarryLocalPrefTowardInternalPeer proves that the builders
// of the other families send LOCAL_PREF to an internal peer.
//
// VALIDATES: one route of BuildVPN, BuildLabeledUnicast, BuildEVPN and BuildPlugin
// each, with a stated LOCAL_PREF. The UPDATE for an internal peer holds LOCAL_PREF
// once, with that value, and the UPDATE for an external peer holds none.
// PREVENTS: a builder that leaves LOCAL_PREF out of its iBGP MP_REACH_NLRI UPDATE,
// sends the default 100 in place of the stated value, or sends it on every session.
//
// RFC requirement: RFC4760-3-4 positive -- a VPN, a labeled unicast, an EVPN and an SR
// Policy route, built by BuildVPN, BuildLabeledUnicast, BuildEVPN and BuildPlugin, each
// leave on iBGP as an MP_REACH_NLRI UPDATE carrying once the LOCAL_PREF the route states
// (210, 220, 230 and 240), and on eBGP as an MP_REACH_NLRI UPDATE with no LOCAL_PREF.
// BuildEVPN is the builder of the command `ze bgp encode`; a configured EVPN route of a
// session goes through BuildPlugin.
func TestRFC4760FamilyBuildersCarryLocalPrefTowardInternalPeer(t *testing.T) {
	for _, route := range familyBuilderRoutes {
		for _, session := range familyBuilderSessions {
			t.Run(route.name+"/"+session.name, func(t *testing.T) {
				attrs := route.announce(t, session.internal)
				if !session.internal {
					value, found := findPathAttr(t, attrs, attribute.AttrLocalPref)
					require.False(t, found, "LOCAL_PREF %x is present on eBGP", value)
					return
				}
				localPref, err := attribute.ParseLocalPref(soleFamilyAttr(t, attrs, attribute.AttrLocalPref, "LOCAL_PREF"))
				require.NoError(t, err)
				require.Equal(t, route.localPref, localPref, "LOCAL_PREF value")
			})
		}
	}
}
