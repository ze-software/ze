// Detail: register_route_value_kinds.go -- the value kinds of show rib's `| limit` keys, moved from the BGP subsystem

package sysrib

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/routingtable"
)

// kindCase is one value a kind's check is asked about, with the canonical
// answer and verdict it must give.
type kindCase struct {
	value     string
	canonical string
	verdict   command.ValueVerdict
}

// judgeKindCases runs every case through the check registered under kindName,
// so the test reads the registry the dispatcher reads, not the helper alone.
func judgeKindCases(t *testing.T, kindName string, cases []kindCase) {
	t.Helper()
	kind, registered := command.LookupValueKind(kindName)
	if !registered {
		t.Fatalf("value kind %s is not registered", kindName)
	}
	for _, tc := range cases {
		canonical, verdict, _ := kind.Check(tc.value)
		if verdict != tc.verdict {
			t.Errorf("%s(%q): verdict %d, want %d", kindName, tc.value, verdict, tc.verdict)
			continue
		}
		if canonical != tc.canonical {
			t.Errorf("%s(%q): canonical %q, want %q", kindName, tc.value, canonical, tc.canonical)
		}
	}
}

// TestValueKindsRegisteredOnce proves each value kind show rib's keys and
// default selector name, and BGP's keys share, is registered by the system
// RIB with the system RIB's own check, in a test binary that links no BGP.
// A second registration panics at init (command.RegisterValueKind), so a
// binary linking both the system RIB and the BGP subsystem proves BGP
// registers none of them by starting at all
// (internal/component/bgp/plugin, TestShowBGPRibLeftoverRedirectAfterKindMove).
//
// VALIDATES: spec-show-rib-3-sysrib AC-11, the registration half: the five
// moved kinds, and routing-table, registered once, by the system RIB.
// PREVENTS: a kind left registered only by the BGP subsystem, so a build
// without ze_bgp cannot judge `show rib 10.0.` or `| limit protocol`.
func TestValueKindsRegisteredOnce(t *testing.T) {
	for name, check := range map[string]command.ValueCheck{
		valueKindAddressFamily:    checkAddressFamily,
		valueKindRouteProtocol:    checkRouteProtocol,
		valueKindExactPrefix:      checkExactPrefix,
		valueKindRoutePrefixText:  checkRoutePrefixText,
		valueKindIPPrefixFragment: checkIPPrefixFragment,
		valueKindRoutingTable:     checkRoutingTable,
		valueKindRoutingTableID:   checkRoutingTableID,
	} {
		kind, registered := command.LookupValueKind(name)
		if !assert.True(t, registered, "%s is registered in a build without BGP", name) {
			continue
		}
		assert.Equal(t, reflect.ValueOf(check).Pointer(), reflect.ValueOf(kind.Check).Pointer(),
			"%s is registered with the system RIB's check", name)
		assert.Nil(t, kind.Belongs, "%s carries no Belongs: a leftover word's fix comes from its command's redirect", name)
	}
}

// TestAddressFamilyKind pins the address-family check, unchanged by its move.
//
// VALIDATES: a registered family name is accepted and answered lowered; a
// short form is unknown; a value past the bound or outside the family
// notation is malformed (never echoed).
// PREVENTS: `| limit family ipv4` being expanded to ipv4/unicast, which the
// 2026-12-10 owner decision keeps refused, and an unbounded operator word
// being lowered or echoed.
func TestAddressFamilyKind(t *testing.T) {
	judgeKindCases(t, valueKindAddressFamily, []kindCase{
		{"ipv4/unicast", "ipv4/unicast", command.ValueAccepted},
		{"IPv6/Unicast", "ipv6/unicast", command.ValueAccepted},
		{"ipv4", "", command.ValueUnknown},
		{"l2vpn", "", command.ValueUnknown},
		{"foo/bar", "", command.ValueUnknown},
		{"", "", command.ValueMalformed},
		{strings.Repeat("a", familyNameLenMax+1), "", command.ValueMalformed},
		{"ipv4;rm", "", command.ValueMalformed},
		{"ipv4 unicast", "", command.ValueMalformed},
		{"ipv4\n", "", command.ValueMalformed},
	})
}

// testRouteProtocol is a protocol this test registers, with a valid drain
// disposition so no drain check of this test binary refuses it. The
// redistribution registry has no unregister; the name is unique to this test.
const testRouteProtocol = "limit-kind-test-protocol"

// TestRouteProtocolKind pins route-protocol, unchanged by its move.
//
// VALIDATES: a name the redistribution registry holds is accepted as
// registered, a name it does not hold is unknown, and the kind enumerates the
// same registry its check reads.
// PREVENTS: a form check filling into a fix a protocol the RIB then refuses.
func TestRouteProtocolKind(t *testing.T) {
	redistevents.RegisterProtocol(testRouteProtocol, redistevents.NoDrain("test fixture"))
	judgeKindCases(t, valueKindRouteProtocol, []kindCase{
		{testRouteProtocol, testRouteProtocol, command.ValueAccepted},
		{"no-such-protocol", "", command.ValueUnknown},
	})
	kind, _ := command.LookupValueKind(valueKindRouteProtocol)
	enumerated := kind.Enumerate()
	found := false
	for _, name := range enumerated {
		if name == testRouteProtocol {
			found = true
		}
		if _, verdict, _ := kind.Check(name); verdict != command.ValueAccepted {
			t.Errorf("enumerated protocol %q is refused by the check", name)
		}
	}
	if !found {
		t.Errorf("enumeration %v misses the registered %s", enumerated, testRouteProtocol)
	}
}

// TestExactPrefixKindAcceptsWhatTheRIBAccepted pins the exact-prefix kind to
// the values the RIB's `| limit exact` accepted and refused before the
// dispatcher judged them, unchanged by its move.
//
// VALIDATES: a masked IPv4 or IPv6 prefix is accepted; a bare address, a
// zone, host bits, a mask past the address length and text are refused.
// PREVENTS: the kind masking `10.0.0.1/8` into a prefix the operator did not
// write, or accepting a bare address the RIB read as nothing.
func TestExactPrefixKindAcceptsWhatTheRIBAccepted(t *testing.T) {
	judgeKindCases(t, valueKindExactPrefix, []kindCase{
		{"10.0.0.0/8", "10.0.0.0/8", command.ValueAccepted},
		{"2001:db8::/32", "2001:db8::/32", command.ValueAccepted},
		{"2001:DB8::/32", "2001:db8::/32", command.ValueAccepted},
		{"192.0.0.0/2", "192.0.0.0/2", command.ValueAccepted},
		{"::/0", "::/0", command.ValueAccepted},
		{"10.1.2.3", "", command.ValueMalformed},
		{"2001:db8::1", "", command.ValueMalformed},
		{"not-a-prefix", "", command.ValueMalformed},
		{"10.0.0.0/33", "", command.ValueMalformed},
		{"2001:db8:::/32", "", command.ValueMalformed},
		{"fe80::%eth0/64", "", command.ValueMalformed},
		{"fe80::1%eth0", "", command.ValueMalformed},
		{"10.0.0.1/8", "", command.ValueMalformed},
		{"2001:db8::1/32", "", command.ValueMalformed},
		{"-1", "", command.ValueMalformed},
	})
}

// TestRoutePrefixTextKindAcceptsWhatTheRIBAccepted pins route-prefix-text to
// the values the RIB's `| limit prefix` matched against before the dispatcher
// judged them, unchanged by its move.
//
// VALIDATES: a whole prefix, a prefix with host bits, partial leading text and
// a word that begins no prefix are all accepted as typed, never masked; an
// empty value, a space, a control character and a value past 255 bytes are
// refused (the 255-byte boundary on both sides).
// PREVENTS: the kind narrowing the documented text filter to whole IP
// prefixes (`show rib 10.0.` refused), or masking `10.0.0.1/8` into a prefix
// the operator did not write.
func TestRoutePrefixTextKindAcceptsWhatTheRIBAccepted(t *testing.T) {
	judgeKindCases(t, valueKindRoutePrefixText, []kindCase{
		{"10.0.0.0/8", "10.0.0.0/8", command.ValueAccepted},
		{"10.0.", "10.0.", command.ValueAccepted},
		{"10.0.0.1/8", "10.0.0.1/8", command.ValueAccepted},
		{"2001:db8:", "2001:db8:", command.ValueAccepted},
		{"foo", "foo", command.ValueAccepted},
		{strings.Repeat("1", 255), strings.Repeat("1", 255), command.ValueAccepted},
		{"", "", command.ValueMalformed},
		{strings.Repeat("1", 256), "", command.ValueMalformed},
		{"10.0. 10.1.", "", command.ValueMalformed},
		{"10.0.\x01", "", command.ValueMalformed},
	})
}

// TestRoutingTableKind pins the routing-table kind of show rib's
// `| limit table` key: `default` is the kernel main table in every process,
// a configured name is accepted where the registry holds it, and a name or a
// number it does not resolve is unknown, never answered with no rows.
//
// VALIDATES: spec-show-rib-3-sysrib E-3 and AC-4 (`| limit table default`,
// `| limit table nosuch` refused); the 64-byte bound on both sides.
// PREVENTS: a table name the daemon does not have narrowing to no rows, or a
// kernel table ID typed in place of its configured name.
func TestRoutingTableKind(t *testing.T) {
	previous := routingtable.GetRegistry()
	t.Cleanup(func() { routingtable.SetRegistry(previous) })
	routingtable.SetRegistry(routingtable.New(map[string]uint32{"customers": 100}))
	judgeKindCases(t, valueKindRoutingTable, []kindCase{
		{routingtable.MainTableName, routingtable.MainTableName, command.ValueAccepted},
		{"customers", "customers", command.ValueAccepted},
		{"nosuch", "", command.ValueUnknown},
		{"100", "", command.ValueUnknown},
		{strings.Repeat("t", routingTableNameBytesMax), "", command.ValueUnknown},
		{strings.Repeat("t", routingTableNameBytesMax+1), "", command.ValueMalformed},
		{"", "", command.ValueMalformed},
		{"two words", "", command.ValueMalformed},
		{"ctl\x01char", "", command.ValueMalformed},
	})
}

// TestIPPrefixFragmentEdges proves the IP prefix fragment kind accepts every
// start of an IPv4 or IPv6 prefix as netip prints one, in lower case, and
// refuses a word that cannot begin one, at the edges of each rule, unchanged
// by its move.
//
// VALIDATES: the octet range and leading-zero rule, the IPv6 group, `::` and
// group-count rules, the colon an IPv6 fragment needs, and the mask rule
// (commands.md, the 2026-12-12 row on the word after the route command); the
// 43-byte bound on both sides.
// PREVENTS: a peer name, an AS number, a protocol name or a mistyped address
// read as prefix text that answers no rows.
func TestIPPrefixFragmentEdges(t *testing.T) {
	longest := "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff/128"
	if len(longest) != ipPrefixFragmentBytesMax {
		t.Fatalf("the longest printed prefix is %d bytes, the bound %d", len(longest), ipPrefixFragmentBytesMax)
	}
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
		{longest, longest},
	} {
		canonical, verdict, _ := checkIPPrefixFragment(tc.value)
		assert.Equal(t, command.ValueAccepted, verdict, "%q", tc.value)
		assert.Equal(t, tc.canonical, canonical, "%q", tc.value)
	}
	for _, value := range []string{
		"",
		longest + "0",      // one byte past the bound
		"256.",             // an octet above 255
		"65000",            // an AS number: its first octet would exceed 255
		"010.",             // a leading zero netip never prints
		"1.2.3.4.",         // a fifth octet
		".10",              // an empty first octet
		"fe80",             // hex with no colon: judged as IPv4, refused
		"dead",             // hex with no colon, a word no protocol registers
		"2001",             // a number with no colon above 255
		"member-a",         // a peer name
		"static",           // a protocol name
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

// reasonCase is one value a kind's check refuses, the words its reason must
// hold, and the words it must not, the value as typed among them.
type reasonCase struct {
	kind    string
	value   string
	holds   []string
	lacks   []string
	verdict command.ValueVerdict
}

// TestMovedKindsGiveTheProducerReason proves the moved kinds keep the reasons
// their producers gave: a prefix with host bits set names the network that
// holds it, an address typed as an exact prefix says it has no length, and
// neither echoes the value; a short-form family is refused with no reason of
// its own, so the refusal keeps the kind's enumeration.
//
// VALIDATES: the refusal reasons of exact-prefix and address-family,
// unchanged by their move from the BGP subsystem.
// PREVENTS: a refusal whose why only restates the kind's form, or one that
// echoes a malformed value through its reason.
func TestMovedKindsGiveTheProducerReason(t *testing.T) {
	for _, tc := range []reasonCase{
		{kind: valueKindExactPrefix, value: "10.0.0.1/8", verdict: command.ValueMalformed,
			holds: []string{"host bits set", "10.0.0.0/8", "longest-match"}, lacks: []string{"10.0.0.1/8"}},
		{kind: valueKindExactPrefix, value: "10.0.0.1", verdict: command.ValueMalformed,
			holds: []string{"no prefix length", "longest-match"}, lacks: []string{"10.0.0.1"}},
		{kind: valueKindAddressFamily, value: "ipv4", verdict: command.ValueUnknown},
	} {
		kind, registered := command.LookupValueKind(tc.kind)
		if !registered {
			t.Fatalf("kind %s is not registered", tc.kind)
		}
		canonical, verdict, reason := kind.Check(tc.value)
		if verdict != tc.verdict || canonical != "" {
			t.Errorf("%s Check(%q) = %q, %v; want %v", tc.kind, tc.value, canonical, verdict, tc.verdict)
		}
		if len(tc.holds) == 0 && reason != "" {
			t.Errorf("%s Check(%q) reason %q, want none: the kind's own sentence covers it", tc.kind, tc.value, reason)
		}
		for _, want := range tc.holds {
			if !strings.Contains(reason, want) {
				t.Errorf("%s Check(%q) reason %q, want it to hold %q", tc.kind, tc.value, reason, want)
			}
		}
		for _, banned := range tc.lacks {
			if strings.Contains(reason, banned) {
				t.Errorf("%s Check(%q) reason %q echoes %q", tc.kind, tc.value, reason, banned)
			}
		}
	}
}

// TestTableIDKind pins what `| limit table-id` takes.
//
// VALIDATES: spec-vrf-2 AC-18: the number of the main table and of a table the
// daemon's Loc-RIB holds is accepted, another number is unknown, a word is
// malformed, and the kind enumerates exactly what it accepts.
// PREVENTS: a mistyped number answered with an empty table.
func TestTableIDKind(t *testing.T) {
	if _, err := locrib.DefaultTables().Table(1777); err != nil {
		t.Fatal(err)
	}
	judgeKindCases(t, valueKindRoutingTableID, []kindCase{
		{"254", "254", command.ValueAccepted},
		{"1777", "1777", command.ValueAccepted},
		{"1778", "", command.ValueUnknown},
		{"0", "", command.ValueUnknown},
		{"default", "", command.ValueMalformed},
		{"4294967296", "", command.ValueMalformed},
	})
	kind, registered := command.LookupValueKind(valueKindRoutingTableID)
	if !registered {
		t.Fatal("the kind is not registered")
	}
	offered := kind.Enumerate()
	assert.Contains(t, offered, "254")
	assert.Contains(t, offered, "1777")
	for _, value := range offered {
		_, verdict, _ := kind.Check(value)
		assert.Equal(t, command.ValueAccepted, verdict, "%s is offered and refused", value)
	}
}
