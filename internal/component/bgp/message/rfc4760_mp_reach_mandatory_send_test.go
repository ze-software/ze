package message

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref proves the
// sender side of the attributes an MP_REACH_NLRI UPDATE must carry.
//
// VALIDATES: an IPv6 route built by UpdateBuilder.BuildUnicast carries
// MP_REACH_NLRI with ORIGIN and AS_PATH on eBGP and on iBGP, and LOCAL_PREF on
// iBGP alone. A route that states the three sends the values it states, and a route
// that states none (no Origin, no AS path, no LOCAL_PREF value) sends Ze's
// defaults.
// PREVENTS: a builder that emits only the attributes the caller filled in, so
// a bare route leaves as an MP_REACH UPDATE without its mandatory attributes,
// a builder that loses an attribute because the caller did fill it in, and a
// builder that writes LOCAL_PREF on every session.
//
// RFC requirement: RFC4760-3-3 positive -- a route that states ORIGIN INCOMPLETE and the AS
// path 64500 64501 leaves, on eBGP and on iBGP, as an MP_REACH_NLRI UPDATE carrying ORIGIN
// INCOMPLETE and that AS path, behind the local AS 65001 on eBGP and unchanged on iBGP.
// RFC requirement: RFC4760-3-3 negative -- a route that states no ORIGIN and no AS path still
// leaves, on eBGP and on iBGP, as an MP_REACH_NLRI UPDATE carrying both: ORIGIN IGP, and an
// AS_PATH that holds 65001 on eBGP and no AS number on iBGP.
// RFC requirement: RFC4760-3-4 positive -- a route that states LOCAL_PREF 250 leaves on iBGP
// as an MP_REACH_NLRI UPDATE carrying LOCAL_PREF 250.
// RFC requirement: RFC4760-3-4 negative -- a route that states no LOCAL_PREF value still
// leaves on iBGP as an MP_REACH_NLRI UPDATE carrying LOCAL_PREF 100, and on eBGP neither the
// stated nor the bare route carries LOCAL_PREF.
func TestRFC4760MPReachUpdateCarriesOriginASPathAndIBGPLocalPref(t *testing.T) {
	routes := []struct {
		name       string
		params     *UnicastParams
		origin     attribute.Origin
		asPathEBGP []uint32
		asPathIBGP []uint32
		localPref  attribute.LocalPref
	}{
		{
			// No value here is the one a bare route sends, so the two routes
			// are two inputs.
			name: "stated",
			params: &UnicastParams{
				Prefix:             netip.MustParsePrefix("2001:db8::/64"),
				NextHop:            netip.MustParseAddr("2001:db8::1"),
				Origin:             attribute.OriginIncomplete,
				ASPath:             []uint32{64500, 64501},
				LocalPreference:    250,
				HasLocalPreference: true,
			},
			origin:     attribute.OriginIncomplete,
			asPathEBGP: []uint32{65001, 64500, 64501},
			asPathIBGP: []uint32{64500, 64501},
			localPref:  250,
		},
		{
			name: "bare",
			params: &UnicastParams{
				Prefix:  netip.MustParsePrefix("2001:db8:1::/48"),
				NextHop: netip.MustParseAddr("2001:db8::1"),
			},
			origin:     attribute.OriginIGP,
			asPathEBGP: []uint32{65001},
			asPathIBGP: nil, // the AS_PATH is present and empty
			localPref:  100,
		},
	}
	for _, route := range routes {
		for _, isIBGP := range []bool{false, true} {
			session, asPath := "ebgp", route.asPathEBGP
			if isIBGP {
				session, asPath = "ibgp", route.asPathIBGP
			}
			t.Run(route.name+"/"+session, func(t *testing.T) {
				upd := mustBuildUnicast(t, NewUpdateBuilder(65001, isIBGP, true, false), route.params)
				codes := attrCodesInBlob(upd.PathAttributes)
				require.True(t, codes[attrCodeMPReachNLRI], "MP_REACH_NLRI is missing")
				require.True(t, codes[attrCodeOrigin], "ORIGIN is missing")
				require.True(t, codes[attrCodeASPath], "AS_PATH is missing")
				if isIBGP {
					require.True(t, codes[attrCodeLocalPref], "LOCAL_PREF is missing")
				} else {
					require.False(t, codes[attrCodeLocalPref], "LOCAL_PREF is present on eBGP")
				}

				value, _ := findPathAttr(t, upd.PathAttributes, attribute.AttrOrigin)
				origin, err := attribute.ParseOrigin(value)
				require.NoError(t, err)
				require.Equal(t, route.origin, origin, "ORIGIN value")
				require.Equal(t, asPath, asPathASNs(t, upd.PathAttributes, true), "AS_PATH value")
				if isIBGP {
					value, _ = findPathAttr(t, upd.PathAttributes, attribute.AttrLocalPref)
					localPref, parseErr := attribute.ParseLocalPref(value)
					require.NoError(t, parseErr)
					require.Equal(t, route.localPref, localPref, "LOCAL_PREF value")
				}
			})
		}
	}
}
