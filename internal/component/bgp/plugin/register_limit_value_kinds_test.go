// Detail: register_limit_value_kinds.go — the BGP value kinds of `| limit` keys

package plugin

import (
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/selector"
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

// TestAddressFamilyKind pins the address-family check.
//
// VALIDATES: a registered family name is accepted and answered lowered; a
// short form is unknown; a value past the bound or outside the family
// notation is malformed (never echoed).
// PREVENTS: `| limit family ipv4` being expanded to ipv4/unicast, which the
// 2026-12-10 owner decision keeps refused, and an unbounded operator word
// being lowered or echoed.
func TestAddressFamilyKind(t *testing.T) {
	judgeKindCases(t, ValueKindAddressFamily, []kindCase{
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

// TestIPPrefixKind pins the ip-prefix check.
//
// VALIDATES: net.ParseCIDR's set is accepted and answered as the network it
// names; an address with no length is malformed.
// PREVENTS: the fix of a retired `roa <prefix>` carrying a host address the
// RPKI handler would then refuse.
func TestIPPrefixKind(t *testing.T) {
	judgeKindCases(t, ValueKindIPPrefix, []kindCase{
		{"192.0.2.0/24", "192.0.2.0/24", command.ValueAccepted},
		{"192.0.2.1/24", "192.0.2.0/24", command.ValueAccepted},
		{"2001:db8::1/32", "2001:db8::/32", command.ValueAccepted},
		{"192.0.2.1", "", command.ValueMalformed},
		{"64500", "", command.ValueMalformed},
		{"foo", "", command.ValueMalformed},
	})
}

// TestASNumberKinds pins as-number and nonzero-as-number.
//
// VALIDATES: asn.Parse's plain and asdot spellings are accepted and answered
// in decimal; nonzero-as-number refuses AS 0 in either spelling.
// PREVENTS: the IRR key accepting the reserved AS 0 its handler refused.
func TestASNumberKinds(t *testing.T) {
	judgeKindCases(t, ValueKindASNumber, []kindCase{
		{"64500", "64500", command.ValueAccepted},
		{"1.10", "65546", command.ValueAccepted},
		{"0", "0", command.ValueAccepted},
		{"4294967295", "4294967295", command.ValueAccepted},
		{"4294967296", "", command.ValueMalformed},
		{"as64500", "", command.ValueMalformed},
		{"-1", "", command.ValueMalformed},
		{"192.0.2.0/24", "", command.ValueMalformed},
	})
	judgeKindCases(t, ValueKindNonzeroASNumber, []kindCase{
		{"64500", "64500", command.ValueAccepted},
		{"1", "1", command.ValueAccepted},
		{"1.10", "65546", command.ValueAccepted},
		{"0", "", command.ValueMalformed},
		{"0.0", "", command.ValueMalformed},
		{"foo", "", command.ValueMalformed},
	})
}

// TestPeerKinds pins peer-selector and peer-selection.
//
// VALIDATES: peer-selector accepts only a selector naming one peer, an
// address (answered as netip.Addr prints it) or a name (as typed);
// peer-selection accepts every form selector.Parse accepts, as typed.
// PREVENTS: an IRR `| limit peer` value the handler cannot match (a glob,
// as<N>, *, an exclusion, a list) answering no rows.
func TestPeerKinds(t *testing.T) {
	judgeKindCases(t, ValueKindPeerSelector, []kindCase{
		{"192.0.2.1", "192.0.2.1", command.ValueAccepted},
		{"2001:DB8::1", "2001:db8::1", command.ValueAccepted},
		{"192.0.2.1:179", "192.0.2.1", command.ValueAccepted},
		{"edge1", "edge1", command.ValueAccepted},
		{"*", "", command.ValueMalformed},
		{"!192.0.2.1", "", command.ValueMalformed},
		{"!edge1", "", command.ValueMalformed},
		{"192.0.2.1,192.0.2.2", "", command.ValueMalformed},
		{"as65001", "", command.ValueMalformed},
		{"192.0.2.*", "", command.ValueMalformed},
		{"!*", "", command.ValueMalformed},
	})
	judgeKindCases(t, ValueKindPeerSelection, []kindCase{
		{"*", "*", command.ValueAccepted},
		{"192.0.2.1", "192.0.2.1", command.ValueAccepted},
		{"edge1", "edge1", command.ValueAccepted},
		{"!192.0.2.1", "!192.0.2.1", command.ValueAccepted},
		{"as65001", "as65001", command.ValueAccepted},
		{"192.0.2.*", "192.0.2.*", command.ValueAccepted},
		{"192.0.2.1,192.0.2.2", "192.0.2.1,192.0.2.2", command.ValueAccepted},
		{"!*", "", command.ValueMalformed},
		{"!", "", command.ValueMalformed},
		{"192.0.2.1,,192.0.2.2", "", command.ValueMalformed},
		{"192.0.2.1,edge1", "", command.ValueMalformed},
		{"!192.0.2.1,192.0.2.2", "", command.ValueMalformed},
	})
}

// TestPeerKindsBoundTheName pins the name bound of peer-selector and
// peer-selection.
//
// VALIDATES: a peer name of selector.PeerNameLenMax bytes is accepted by both
// kinds, excluded or not; one byte more is malformed; a list of addresses
// longer than that bound stays accepted, because the bound is on a name, not
// on the selector.
// PREVENTS: a `| limit peer` name no configured peer can carry (config refuses
// it) streaming or answering nothing; the 253-byte limit the retired
// `monitor event peer` parser held was lost when the peer-selection kind
// replaced it, with nothing in its place.
func TestPeerKindsBoundTheName(t *testing.T) {
	longest := strings.Repeat("p", selector.PeerNameLenMax)
	tooLong := longest + "p"
	addresses := strings.TrimSuffix(strings.Repeat("2001:db8:ffff:ffff:ffff:ffff:ffff:ffff,", 8), ",")
	if len(addresses) <= selector.PeerNameLenMax {
		t.Fatalf("address list of %d bytes does not pass the name bound", len(addresses))
	}
	judgeKindCases(t, ValueKindPeerSelection, []kindCase{
		{longest, longest, command.ValueAccepted},
		{"!" + longest, "!" + longest, command.ValueAccepted},
		{tooLong, "", command.ValueMalformed},
		{"!" + tooLong, "", command.ValueMalformed},
		{addresses, addresses, command.ValueAccepted},
	})
	judgeKindCases(t, ValueKindPeerSelector, []kindCase{
		{longest, longest, command.ValueAccepted},
		{tooLong, "", command.ValueMalformed},
	})

	// Both kinds state the bound in the why of their refusal.
	for _, kindName := range []string{ValueKindPeerSelector, ValueKindPeerSelection} {
		kind, registered := command.LookupValueKind(kindName)
		if !registered {
			t.Fatalf("value kind %s is not registered", kindName)
		}
		if !strings.HasSuffix(kind.Form, "; a peer name is at most 255 bytes") {
			t.Errorf("%s: the refusal's why does not state the name bound: %q", kindName, kind.Form)
		}
	}
}

// testRouteProtocol is a protocol this test registers, with a valid drain
// disposition so no drain check of this test binary refuses it. The
// redistribution registry has no unregister; the name is unique to this test.
const testRouteProtocol = "limit-kind-test-protocol"

// TestRouteProtocolKind pins route-protocol.
//
// VALIDATES: a name the redistribution registry holds is accepted as
// registered, a name it does not hold is unknown, and the kind enumerates the
// same registry its check reads.
// PREVENTS: a form check filling into a fix a protocol the RIB then refuses.
func TestRouteProtocolKind(t *testing.T) {
	redistevents.RegisterProtocol(testRouteProtocol, redistevents.NoDrain("test fixture"))
	judgeKindCases(t, ValueKindRouteProtocol, []kindCase{
		{testRouteProtocol, testRouteProtocol, command.ValueAccepted},
		{"no-such-protocol", "", command.ValueUnknown},
	})
	kind, _ := command.LookupValueKind(ValueKindRouteProtocol)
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

// TestIPPrefixAndASNumberDisjointByForm pins AC-11's disjointness: an
// ip-prefix value holds a `/`, an as-number value never does, so no word is
// accepted by both, and the retired patterns `roa <prefix>` and `roa <asn>` of
// `show bgp rpki` never tie.
//
// VALIDATES: over a corpus of each kind's accepted spellings and the near
// misses between them, no value is accepted by both kinds, every accepted
// prefix holds a `/`, and no accepted AS number does.
// PREVENTS: a widened check making `show bgp rpki roa <word>` match both
// typed patterns, which the dispatcher would then answer only with `roa *`.
func TestIPPrefixAndASNumberDisjointByForm(t *testing.T) {
	prefixKind, registered := command.LookupValueKind(ValueKindIPPrefix)
	if !registered {
		t.Fatal("ip-prefix is not registered")
	}
	asnKind, registered := command.LookupValueKind(ValueKindASNumber)
	if !registered {
		t.Fatal("as-number is not registered")
	}
	corpus := []string{
		"192.0.2.0/24", "192.0.2.1/32", "2001:db8::/32", "0.0.0.0/0", "::/0",
		"64500", "0", "4294967295", "1.10", "65535.65535", "0.0",
		"1/1", "64500/24", "1.10/16", "192.0.2.1", "10", "10.0", "10.0.0.0/8",
	}
	acceptedEither := 0
	for _, value := range corpus {
		_, prefixVerdict, _ := prefixKind.Check(value)
		_, asnVerdict, _ := asnKind.Check(value)
		prefixAccepted := prefixVerdict == command.ValueAccepted
		asnAccepted := asnVerdict == command.ValueAccepted
		if prefixAccepted && asnAccepted {
			t.Errorf("%q is accepted by both ip-prefix and as-number", value)
		}
		if prefixAccepted && !strings.Contains(value, "/") {
			t.Errorf("ip-prefix accepted %q, which holds no /", value)
		}
		if asnAccepted && strings.Contains(value, "/") {
			t.Errorf("as-number accepted %q, which holds a /", value)
		}
		if prefixAccepted || asnAccepted {
			acceptedEither++
		}
	}
	if acceptedEither < 10 {
		t.Errorf("only %d corpus values were accepted by either kind; the corpus no longer exercises them", acceptedEither)
	}
}
