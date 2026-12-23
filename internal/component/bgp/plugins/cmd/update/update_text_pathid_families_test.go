package update

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/nlri"
)

// encodeTextNLRI parses the words after `update text` and returns the octets of
// the one NLRI they add or delete, as the reactor writes them for a session
// whose ADD-PATH negotiation is addPath.
func encodeTextNLRI(t *testing.T, words string, addPath bool) []byte {
	t.Helper()
	result, err := ParseUpdateText(strings.Fields(words))
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	routes := append(append([]nlri.NLRI{}, result.Groups[0].Announce...), result.Groups[0].Withdraw...)
	require.Len(t, routes, 1)
	buf := make([]byte, nlri.LenWithContext(routes[0], addPath))
	require.Equal(t, len(buf), nlri.WriteNLRI(routes[0], buf, 0, addPath))
	return buf
}

// TestPathInformationOfFlowSpecAndL2VPNSections writes the same section with no
// identifier, with 7 and with 0, for each family whose section parser builds its
// own encoder arguments.
//
// VALIDATES: the identifier precedes the unchanged payload for add and del, 0
// included, and is left out when the session did not negotiate ADD-PATH.
// PREVENTS: path-information accepted and dropped in silence for these families.
// MUTATION: passing `0, false` to encodeViaRegistry in one of the three section
// parsers fails that parser's families.
func TestPathInformationOfFlowSpecAndL2VPNSections(t *testing.T) {
	for _, tc := range []struct{ family, route string }{
		{"ipv4/flow", "destination-ipv4 10.0.0.0/24 protocol tcp"},
		{"ipv6/flow", "destination-ipv6 2001:db8::/32"},
		{"ipv4/flow-vpn", "rd 65000:100 destination-ipv4 10.0.0.0/24"},
		{"ipv6/flow-vpn", "rd 65000:200 destination-ipv6 2001:db8::/32"},
		{"l2vpn/vpls", "rd 1:1 ve-id 1 ve-block-offset 0 ve-block-size 10 label-base 1000"},
		{"l2vpn/evpn", "mac-ip rd 1:1 mac 00:11:22:33:44:55 label 100"},
	} {
		for _, verb := range []string{"add", "del"} {
			t.Run(tc.family+"/"+verb, func(t *testing.T) {
				section := "mp " + tc.family + " " + verb + " " + tc.route
				payload := encodeTextNLRI(t, section, false)

				seven := encodeTextNLRI(t, "path-information 7 "+section, true)
				assert.Equal(t, append([]byte{0, 0, 0, 7}, payload...), seven)
				assert.Equal(t, payload, encodeTextNLRI(t, "path-information 7 "+section, false))

				result, err := ParseUpdateText(strings.Fields("path-information 0 " + section))
				require.NoError(t, err)
				routes := append(append([]nlri.NLRI{}, result.Groups[0].Announce...), result.Groups[0].Withdraw...)
				require.Len(t, routes, 1)
				assert.True(t, nlri.HasPathID(routes[0]), "path-information 0 names an identifier")
			})
		}
	}
}

// TestPathInformationAppliesToEveryFlowSpecRule adds one rule and deletes
// another in one section.
//
// VALIDATES: both carry the identifier written before the section.
// PREVENTS: the identifier applied to the first rule alone.
func TestPathInformationAppliesToEveryFlowSpecRule(t *testing.T) {
	result, err := ParseUpdateText(strings.Fields("path-information 7 mp ipv4/flow" +
		" add destination-ipv4 10.0.0.0/24 del destination-ipv4 10.0.1.0/24"))
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	require.Len(t, result.Groups[0].Announce, 1)
	require.Len(t, result.Groups[0].Withdraw, 1)
	assert.Equal(t, uint32(7), result.Groups[0].Announce[0].PathID())
	assert.Equal(t, uint32(7), result.Groups[0].Withdraw[0].PathID())
}

// TestEVPNOriginationIsCheckedBehindThePathIdentifier adds an Inclusive
// Multicast route, which is refused without a Route Target, under an identifier.
//
// VALIDATES: the origination check still refuses the route without a Route
// Target, and accepts it with one.
// PREVENTS: the check reading the identifier's octets as the NLRI, which passes
// a route it must refuse or refuses one it must pass.
// MUTATION: passing false for the validator's addPath argument.
func TestEVPNOriginationIsCheckedBehindThePathIdentifier(t *testing.T) {
	const section = "mp l2vpn/evpn add multicast rd 65000:7 ip 192.0.2.1"
	_, plain := ParseUpdateText(strings.Fields(section))
	require.Error(t, plain, "the route is refused without an identifier")

	_, err := ParseUpdateText(strings.Fields("path-information 7 " + section))
	require.EqualError(t, err, plain.Error())

	accepted := encodeTextNLRI(t, "path-information 7 extended-community [target:65000:7] "+section, true)
	assert.Equal(t, []byte{0, 0, 0, 7, 3}, accepted[:5], "the identifier, then route type 3")
}
