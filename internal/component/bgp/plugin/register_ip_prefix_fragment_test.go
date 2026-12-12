// Detail: register_rib_value_kinds.go -- checkIPPrefixFragment and ribWordBelongs

package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/command"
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

// TestRIBWordBelongs proves a word the IP prefix fragment refused is sent to
// the `| limit` key of show bgp rib it most likely meant, and a mistyped IP
// form to none.
//
// VALIDATES: ribWordBelongs, in its order: AS number, family, community,
// mistyped IP form, peer.
// PREVENTS: a refusal whose fix names a key that does not take the word.
func TestRIBWordBelongs(t *testing.T) {
	for _, tc := range []struct{ value, key string }{
		{"65000", ribKeyASN},
		{"2001", ribKeyASN},
		{"ipv4/unicast", ribKeyFamily},
		{"65000:100", ribKeyCommunity},
		{"member-a", ribKeyPeer},
		{"as65001", ribKeyPeer},
		{"192.0.2.*", ribKeyPeer},
		{"fe80", ribKeyPeer},
		{"256.", ""},
		{"10.0.0.1/8", ""},
	} {
		key, why := ribWordBelongs(tc.value)
		assert.Equal(t, tc.key, key, "%q", tc.value)
		if tc.key != "" {
			assert.NotEmpty(t, why, "%q: a named key carries its sentence", tc.value)
		}
	}
}
