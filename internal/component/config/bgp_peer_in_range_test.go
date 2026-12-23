// Design: docs/architecture/config/syntax.md -- an address belongs to one peer or to one dynamic group, never to both
// Overview: bgp_peer_in_range.go -- BGPRangeHolding and BGPPeersInRanges, the code under test

package config

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
)

// TestBGPPeersInRanges judges one bgp section per row: the single peer and the
// dynamic group are the variables, and want names each overlap as "peer in
// group by range".
//
// VALIDATES: a peer inside a range is found at the first, a middle and the last
// address of it, in IPv4 and IPv6, through an @group and through a complement
// that leaves other addresses out, standalone, in another group and in the
// dynamic group itself; an address outside is not found.
// PREVENTS: a second reading of the ranges that disagrees with the one a
// connection is admitted by.
// Break: in BGPRangeHolding drop `.Unmap()` and the mapped row goes red, drop
// `.WithZone("")` and the zone row does; in BGPPeersInRanges pass nil for group
// and the inherited row does, or pass policygroup.Lookup{} for groups and the
// @group rows do.
func TestBGPPeersInRanges(t *testing.T) {
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{
			"members":      map[string]any{"cidr": []any{"192.0.2.0/25", "2001:db8:1::/64"}},
			"all-but-peer": map[string]any{"cidr": []any{"192.0.2.10"}, "invert": "yes"},
			"nobody":       map[string]any{"cidr": []any{"none"}},
		},
	})
	dynamic := func(ranges string) string {
		return `"ix": {"connection": {"remote": {"ip": "dynamic", "connect": "false", "range": ` + ranges + `}}}`
	}
	peer := func(ip string) string {
		return `"peer": {"customer": {"connection": {"remote": {"ip": "` + ip + `"}}}}`
	}
	cases := []struct {
		name string
		body string
		want []string
	}{
		{"inside", peer("192.0.2.10") + `, "group": {` + dynamic(`["192.0.2.0/24"]`) + `}`, []string{"bgp peer customer in ix by 192.0.2.0/24"}},
		{"first address", peer("192.0.2.0") + `, "group": {` + dynamic(`["192.0.2.0/24"]`) + `}`, []string{"bgp peer customer in ix by 192.0.2.0/24"}},
		{"last address", peer("192.0.2.255") + `, "group": {` + dynamic(`["192.0.2.0/24"]`) + `}`, []string{"bgp peer customer in ix by 192.0.2.0/24"}},
		{"one before", peer("192.0.1.255") + `, "group": {` + dynamic(`["192.0.2.0/24"]`) + `}`, nil},
		{"one after", peer("192.0.3.0") + `, "group": {` + dynamic(`["192.0.2.0/24"]`) + `}`, nil},
		{"range of one address", peer("192.0.2.10") + `, "group": {` + dynamic(`"192.0.2.10/32"`) + `}`, []string{"bgp peer customer in ix by 192.0.2.10/32"}},
		{"range split around the address", peer("192.0.2.10") + `, "group": {` + dynamic(`["192.0.2.0/29", "192.0.2.8/31", "192.0.2.11/32", "192.0.2.12/30"]`) + `}`, nil},
		{"IPv6 inside", peer("2001:db8:1::7") + `, "group": {` + dynamic(`["192.0.2.0/24", "2001:db8:1::/64"]`) + `}`, []string{"bgp peer customer in ix by 2001:db8:1::/64"}},
		{"IPv6 outside", peer("2001:db8:2::7") + `, "group": {` + dynamic(`["2001:db8:1::/64"]`) + `}`, nil},
		{"IPv4 peer, IPv6 range", peer("192.0.2.10") + `, "group": {` + dynamic(`["::/0"]`) + `}`, nil},
		{"IPv4-mapped address", peer("::ffff:192.0.2.10") + `, "group": {` + dynamic(`["192.0.2.0/24"]`) + `}`, []string{"bgp peer customer in ix by 192.0.2.0/24"}},
		{"link-local with a zone", peer("fe80::1%eth0") + `, "group": {` + dynamic(`["fe80::/10"]`) + `}`, []string{"bgp peer customer in ix by fe80::/10"}},
		{"the longest range is named", peer("192.0.2.10") + `, "group": {` + dynamic(`["192.0.2.0/24", "192.0.2.8/29"]`) + `}`, []string{"bgp peer customer in ix by 192.0.2.8/29"}},
		{"address group", peer("192.0.2.10") + `, "group": {` + dynamic(`["@members"]`) + `}`, []string{"bgp peer customer in ix by 192.0.2.0/25"}},
		{"outside the address group", peer("192.0.2.200") + `, "group": {` + dynamic(`["@members"]`) + `}`, nil},
		{"address group that leaves the peer out", peer("192.0.2.10") + `, "group": {` + dynamic(`["@all-but-peer"]`) + `}`, nil},
		{"address group that leaves another out", peer("192.0.2.11") + `, "group": {` + dynamic(`["@all-but-peer"]`) + `}`, []string{"bgp peer customer in ix by 192.0.2.11/32"}},
		{"range that admits nobody", peer("192.0.2.10") + `, "group": {` + dynamic(`["@nobody"]`) + `}`, nil},
		{
			"peer in another group",
			`"group": {` + dynamic(`["192.0.2.0/24"]`) + `, "transit": {"peer": {"customer": {"connection": {"remote": {"ip": "192.0.2.10"}}}}}}`,
			[]string{"bgp group transit peer customer in ix by 192.0.2.0/24"},
		},
		{
			"peer that inherits its group's address",
			`"group": {` + dynamic(`["192.0.2.0/24"]`) + `, "transit": {"connection": {"remote": {"ip": "192.0.2.10"}}, "peer": {"customer": {}}}}`,
			[]string{"bgp group transit peer customer in ix by 192.0.2.0/24"},
		},
		{
			"peer in the dynamic group itself",
			`"group": {"ix": {"connection": {"remote": {"ip": "dynamic", "range": ["192.0.2.0/24"]}}, "peer": {"customer": {"connection": {"remote": {"ip": "192.0.2.10"}}}}}}`,
			[]string{"bgp group ix peer customer in ix by 192.0.2.0/24"},
		},
		{
			"peer in a group without a range",
			`"group": {"transit": {"peer": {"customer": {"connection": {"remote": {"ip": "192.0.2.10"}}}}}}`,
			nil,
		},
		{
			"two groups hold the address",
			peer("192.0.2.10") + `, "group": {` + dynamic(`["192.0.2.0/24"]`) + `, "all": {"connection": {"remote": {"ip": "dynamic", "range": "0.0.0.0/0"}}}}`,
			[]string{"bgp peer customer in all by 0.0.0.0/0", "bgp peer customer in ix by 192.0.2.0/24"},
		},
		{"peer with no address", `"peer": {"customer": {}}, "group": {` + dynamic(`["0.0.0.0/0"]`) + `}`, nil},
		{"range that does not resolve", peer("192.0.2.10") + `, "group": {` + dynamic(`["@missing", "192.0.2.0/24"]`) + `}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, p := range BGPPeersInRanges(bgpSectionFromJSON(t, "{"+tc.body+"}"), groups) {
				got = append(got, FormatEditPath(p.PeerPath())+" in "+p.Group+" by "+p.Range.String())
			}
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestBGPRangeHoldingAnswersNoRange keeps the absent answer apart from a match.
//
// VALIDATES: no range, and no range that contains the address, answer false.
// PREVENTS: a zero prefix read as a match.
// Break: return true in place of held; both assertions go red.
func TestBGPRangeHoldingAnswersNoRange(t *testing.T) {
	addr := netip.MustParseAddr("192.0.2.10")
	_, held := BGPRangeHolding(nil, addr)
	assert.False(t, held)
	_, held = BGPRangeHolding([]netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}, addr)
	assert.False(t, held)
}

// TestRefuseBGPPeersInRanges reads the refusal an operator gets.
//
// VALIDATES: the problem names the peer, its address, the range and the group;
// the reason gives the steps that keep the peer; the fix is one command; a
// second overlap is named too; nothing found is no refusal.
// PREVENTS: a refusal that sends the operator looking for the range or shows
// one overlap at a time.
// Break: drop the loop over found[1:] and the "transit" assertion goes red.
func TestRefuseBGPPeersInRanges(t *testing.T) {
	require.NoError(t, RefuseBGPPeersInRanges(nil))

	err := RefuseBGPPeersInRanges([]BGPPeerInRange{
		{Peer: "customer", Address: netip.MustParseAddr("192.0.2.10"), Group: "ix", Range: netip.MustParsePrefix("192.0.2.0/24"), Members: []string{"192.0.2.0/24"}},
		{Peer: "other", PeerGroup: "transit", Address: netip.MustParseAddr("192.0.2.11"), Group: "ix", Range: netip.MustParsePrefix("192.0.2.0/24"), Members: []string{"192.0.2.0/24"}},
	})
	var refusal *opererr.Error
	require.True(t, errors.As(err, &refusal), "got %T: %v", err, err)
	assert.Equal(t, "bgp peer customer has the address 192.0.2.10, which is inside the range 192.0.2.0/24 of bgp group ix", refusal.Problem())
	assert.Contains(t, refusal.Why(), "never to both")
	assert.Contains(t, refusal.Why(), "`delete bgp group ix connection remote range 192.0.2.0/24`")
	assert.Contains(t, refusal.Why(), "`set bgp group ix connection remote range <prefix>`")
	assert.Contains(t, refusal.Why(), "bgp group transit peer other has the address 192.0.2.11")
	assert.Equal(t, "delete bgp peer customer", refusal.Fix())
}

// TestBGPPeerInRangeNamesTheMemberToChange reads the steps that keep a peer for
// a range of several members.
//
// VALIDATES: a step names each written member that contains the address and no
// other: the delete of that prefix alone, or the address group behind an `@`
// member; two members that both contain the address give two steps.
// PREVENTS: a step that deletes the whole leaf-list, which drops the ranges
// beside the one at fault without a word.
// Break: print bgpRemoteRangeLeaf without the member in Why and the first two
// rows go red; drop the CutPrefix branch and the address group row does.
func TestBGPPeerInRangeNamesTheMemberToChange(t *testing.T) {
	const (
		rule  = "An address belongs to the peer or to the group, never to both. To keep the peer, "
		split = "enter `delete bgp group ix connection remote range 192.0.2.0/24`, then `set bgp group ix connection remote range <prefix>` for each part of 192.0.2.0/24 that leaves 192.0.2.10 out"
		group = "change `policy address-group members`, which the range names, so that it leaves 192.0.2.10 out"
	)
	groups := policygroup.FromSection(map[string]any{
		"address-group": map[string]any{"members": map[string]any{"cidr": []any{"192.0.2.0/25"}}},
	})
	for _, tc := range []struct{ name, ranges, want string }{
		{"one of two ranges", `["192.0.2.0/24", "2001:db8:1::/64"]`, rule + split + "."},
		// Break: drop the isOneAddress branch and this row asks for a part of one address.
		{"one address", `["192.0.2.10/32", "2001:db8:1::/64"]`, rule + "enter `delete bgp group ix connection remote range 192.0.2.10/32`."},
		{"address group", `["2001:db8:1::/64", "@members"]`, rule + group + "."},
		{"both contain the address", `["192.0.2.0/24", "@members"]`, rule + split + "; and " + group + "."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			found := BGPPeersInRanges(bgpSectionFromJSON(t, `{"peer": {"customer": {"connection": {"remote": {"ip": "192.0.2.10"}}}},
				"group": {"ix": {"connection": {"remote": {"ip": "dynamic", "range": `+tc.ranges+`}}}}}`), groups)
			require.Len(t, found, 1)
			assert.Equal(t, tc.want, found[0].Why())
		})
	}
}
