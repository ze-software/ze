// Detail: register_rib_value_kinds.go -- checkIPPrefixFragment and BGP's leftover-word redirect for show bgp rib

package plugin

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	// show bgp rib's `| limit` keys and its default selector of IP forms,
	// beside which this package registers the redirect.
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/cmd/rib"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestIPPrefixFragmentEdges proves the IP prefix fragment kind accepts every
// start of an IPv4 or IPv6 prefix as netip prints one, in lower case, and
// refuses a word that cannot begin one, at the edges of each rule.
//
// VALIDATES: the octet range and leading-zero rule, the IPv6 group, `::` and
// group-count rules, the colon an IPv6 fragment needs, and the mask rule
// (commands.md, the 2026-12-12 row on the word after show bgp rib).
// PREVENTS: a peer name, an AS number or a mistyped address read as prefix
// text that answers no rows.
func TestIPPrefixFragmentEdges(t *testing.T) {
	for _, tc := range []struct{ value, canonical string }{
		{"10.0.", "10.0."},
		{"10.0", "10.0"},
		{"10", "10"},
		{"0", "0"},
		{"255.255.255.", "255.255.255."},
		{"10.1.1.1", "10.1.1.1"},
		{"10.0.0.0/8", "10.0.0.0/8"},
		{"10.0.0.0/", "10.0.0.0/"},
		{"10.0.0.0/2", "10.0.0.0/2"},
		{"fe80:", "fe80:"},
		{"FE80:", "fe80:"},
		{"2001:db8:", "2001:db8:"},
		{"2001:db8::", "2001:db8::"},
		{"2001:db8::/32", "2001:db8::/32"},
		{"::", "::"},
		{":", ":"},
		{"::1", "::1"},
		{"2001:0:db", "2001:0:db"},
		{"1:0:0:", "1:0:0:"}, // can still grow into 1:0:0:1::
		{"1:0:0:1::", "1:0:0:1::"},
		{"1::2:0:0:3:4", "1::2:0:0:3:4"},
		{"::ffff:1:2", "::ffff:1:2"}, // can still grow into ::ffff:1:2:3
		{"::ffff:0:0:0:", "::ffff:0:0:0:"},
		{"1:2:3:4:5:6:7:", "1:2:3:4:5:6:7:"},
		{"1:2:3:4:5:6::", "1:2:3:4:5:6::"},
	} {
		canonical, verdict, _ := checkIPPrefixFragment(tc.value)
		assert.Equal(t, command.ValueAccepted, verdict, "%q", tc.value)
		assert.Equal(t, tc.canonical, canonical, "%q", tc.value)
	}
	for _, value := range []string{
		"",
		"256.",             // an octet above 255
		"65000",            // an AS number: its first octet would exceed 255
		"010.",             // a leading zero netip never prints
		"1.2.3.4.",         // a fifth octet
		".10",              // an empty first octet
		"fe80",             // hex with no colon: judged as IPv4, refused
		"2001",             // a number with no colon above 255
		"member-a",         // a peer name
		"192.0.2.*",        // a glob
		"10.0./8",          // a mask after a partial address
		"10.0.0.1/8",       // host bits set at every mask the text begins
		"10.0.0.0/33",      // a mask past the bit length
		"10.0.0.0/08",      // a leading zero in the mask
		"2001:0db8:",       // a leading zero in a group
		"1:2:3:4:5:6:7:8:", // a ninth group
		"1:2:3:4:5:6:7::",  // seven groups beside :: (netip never writes it)
		"1::2::",           // two ::
		"1:::",             // three colons
		":1",               // a single leading colon
		":1::",             // a later :: cannot repair the first colon
		":1::2",
		"::0:", // a zero group beside :: belongs inside it
		"1:0::2:",
		"1::0",
		"2001:0:0:1:2:3:", // no room for a longer run
		"1:0:0:1::2:3",    // netip compresses the first of two equal runs
		"1:2:3:0:0:",      // the next nonzero group leaves only two places
		"1:0:0::",
		"1::2:0:0:0:",    // the later run is longer even before the last group
		"::ffff:1:2/",    // the slash fixes an address netip prints with dots
		"fe80::1%eth0",   // a zone
		"::ffff:1.2.3.4", // a dotted IPv4 tail
		"12345:",         // a group of five digits
	} {
		_, verdict, _ := checkIPPrefixFragment(value)
		assert.NotEqual(t, command.ValueAccepted, verdict, "%q", value)
	}
}

// ribResolver resolves show bgp rib as the dispatcher does, with no leaf, so
// every word after it is judged by its default selector and its redirect.
func ribResolver(words []string) (command.CommandResolution, error) {
	if len(words) < 3 {
		return command.CommandResolution{}, nil
	}
	if !strings.EqualFold(strings.Join(words[:3], " "), ribCommandShow) {
		return command.CommandResolution{}, nil
	}
	return command.CommandResolution{Path: ribCommandShow, Consumed: 3, Known: true, HoldsArgDefs: true}, nil
}

// TestRIBLeftoverRedirect proves a word after show bgp rib that no IP form
// took is refused with the `| limit` key BGP's registered leftover-word
// redirect takes it as, read as the tail judgment reads it, and a mistyped IP
// form with no key; that the redirect names the kinds its entries are, in
// BGP's order; and that the IP prefix fragment kind carries no Belongs.
//
// VALIDATES: spec-show-rib-1-command-providers AC-6: every word -> key case
// the leftover-word fix of show bgp rib answers, each named key with its
// sentence, in its order: AS number, family, community, mistyped IP form,
// peer; and the line reading of R6 (`show bgp rib 10` is the prefix text, no
// leftover word).
// PREVENTS: a refusal whose fix names a key that does not take the word, a
// mistyped IP form read as a peer, or a second source of the fix beside the
// redirect.
func TestRIBLeftoverRedirect(t *testing.T) {
	entries, found := command.LeftoverRedirectForCommand(ribCommandShow)
	require.True(t, found, "BGP registers the redirect of show bgp rib")
	assert.Equal(t, []command.RedirectEntry{
		{Key: ribKeyASN, Kind: ValueKindASNumber, Why: whyWordIsASN},
		{Key: ribKeyFamily, Kind: ValueKindAddressFamily, Why: whyWordIsFamily},
		{Key: ribKeyCommunity, Kind: ValueKindCommunity, Why: whyWordIsCommunity},
		{Kind: ValueKindMistypedIPForm},
		{Key: ribKeyPeer, Kind: ValueKindPeerSelection, Why: whyWordIsPeer},
	}, entries)
	fragment, registered := command.LookupValueKind(ValueKindIPPrefixFragment)
	require.True(t, registered)
	assert.Nil(t, fragment.Belongs, "the fix comes from the redirect, never from the fragment kind")

	for _, tc := range []struct{ value, key, why string }{
		{"65000", ribKeyASN, whyWordIsASN},
		{"2001", ribKeyASN, whyWordIsASN},
		{"ipv4/unicast", ribKeyFamily, whyWordIsFamily},
		{"65000:100", ribKeyCommunity, whyWordIsCommunity},
		{"member-a", ribKeyPeer, whyWordIsPeer},
		{"as65001", ribKeyPeer, whyWordIsPeer},
		{"192.0.2.*", ribKeyPeer, whyWordIsPeer},
		{"fe80", ribKeyPeer, whyWordIsPeer},
		{"256.", "", ""},
		{"10.0.0.1/8", "", ""},
	} {
		line := ribCommandShow + " " + tc.value
		_, err := command.ReadDispatchLineWith(line, ribResolver)
		refusal, refused := errors.AsType[*opererr.Error](err)
		require.True(t, refused, "%q: want an operator refusal, got %v", line, err)
		if tc.key == "" {
			assert.True(t, strings.HasPrefix(refusal.Fix(), ribCommandShow+" | limit longest-match "),
				"%q: a mistyped IP form names no key, the fix shows the address form: %s", line, refusal.Fix())
			assert.NotContains(t, refusal.Fix(), tc.value, "%q: a word no key took is not copied into the fix", line)
			continue
		}
		assert.Equal(t, ribCommandShow+" | limit "+tc.key+" "+tc.value, refusal.Fix(), "%q", line)
		assert.Contains(t, refusal.Why(), tc.why, "%q: a named key carries its sentence", line)
	}

	prefix, err := command.ReadDispatchLineWith(ribCommandShow+" 10", ribResolver)
	require.NoError(t, err, "the prefix choice takes 10 before any redirect entry is read")
	assert.Equal(t, ribCommandShow+" | limit prefix 10", prefix.Text())
}
