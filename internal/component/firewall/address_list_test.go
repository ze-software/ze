// Design: docs/architecture/core-design.md -- Firewall literal-prefix input contract
// Related: address_list.go -- ParseAddressList and its refusals

package firewall

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
)

func prefixesOf(t *testing.T, texts ...string) []netip.Prefix {
	t.Helper()
	out := make([]netip.Prefix, 0, len(texts))
	for _, text := range texts {
		out = append(out, mustPrefix(t, text))
	}
	return out
}

// operatorError asserts err is an operator error and returns it.
func operatorError(t *testing.T, err error) *opererr.Error {
	t.Helper()
	if err == nil {
		t.Fatal("value was accepted, want a refusal")
	}
	operator, ok := errors.AsType[*opererr.Error](err)
	if !ok {
		t.Fatalf("error %v is not an operator error", err)
	}
	return operator
}

// VALIDATES: the members of a source-address or destination-address
// leaf-list, IPv4 or IPv6 prefixes and bare hosts, parse for both leaves in
// the operator's order, with each bare host as its /32 or /128 prefix. An
// adjacent pair is two members, not an overlap.
// PREVENTS: the operator having to write one term per prefix.
func TestParseAddressMatchAcceptsList(t *testing.T) {
	cases := []struct {
		members []string
		want    []netip.Prefix
	}{
		{
			[]string{"82.219.212.0/24", "192.168.1.0/24", "82.219.0.0/24", "10.0.0.1"},
			prefixesOf(t, "82.219.212.0/24", "192.168.1.0/24", "82.219.0.0/24", "10.0.0.1/32"),
		},
		{[]string{"10.0.0.0/24", "10.0.1.0/24"}, prefixesOf(t, "10.0.0.0/24", "10.0.1.0/24")},
		{[]string{"2001:db8:1::/48", "2001:db8::1"}, prefixesOf(t, "2001:db8:1::/48", "2001:db8::1/128")},
	}
	for _, isSource := range []bool{true, false} {
		for _, tc := range cases {
			match, err := parseAddressMatch(tc.members, isSource)
			if err != nil {
				t.Fatalf("members %q refused: %v", tc.members, err)
			}
			var got []netip.Prefix
			if isSource {
				source, ok := match.(MatchSourceAddress)
				if !ok {
					t.Fatalf("match = %T, want MatchSourceAddress", match)
				}
				got = source.Prefixes
			} else {
				destination, ok := match.(MatchDestinationAddress)
				if !ok {
					t.Fatalf("match = %T, want MatchDestinationAddress", match)
				}
				got = destination.Prefixes
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("%q: prefixes = %v, want %v", tc.members, got, tc.want)
			}
		}
	}
}

// applyMemberCommands applies a fix's member commands to members and answers
// the members left: each command is `delete source-address <member>` or
// `set source-address <member>`, the commands separated by ", " and the last
// one by ", then ".
func applyMemberCommands(t *testing.T, members []string, commands string) []string {
	t.Helper()
	out := slices.Clone(members)
	for command := range strings.SplitSeq(commands, ", ") {
		command = strings.TrimPrefix(command, "then ")
		if member, ok := strings.CutPrefix(command, "delete source-address "); ok {
			index := slices.Index(out, member)
			if index < 0 {
				t.Fatalf("fix deletes %q, which is not a member of %q", member, out)
			}
			out = slices.Delete(out, index, index+1)
			continue
		}
		if member, ok := strings.CutPrefix(command, "set source-address "); ok {
			out = append(out, member)
			continue
		}
		t.Fatalf("fix command %q is not a member delete or set", command)
	}
	return out
}

// requireFixRepairs applies fix to members and requires every term it leaves
// to parse clean: one term for a member repair, this term and its copy for a
// term split.
func requireFixRepairs(t *testing.T, members []string, fix string) {
	t.Helper()
	var terms [][]string
	if split, ok := strings.CutPrefix(fix, "copy this term, then in this term "); ok {
		here, copied, found := strings.Cut(split, ", and in the copy ")
		if !found {
			t.Fatalf("split fix %q names no command for the copy", fix)
		}
		terms = append(terms, applyMemberCommands(t, members, here), applyMemberCommands(t, members, copied))
	} else {
		terms = append(terms, applyMemberCommands(t, members, fix))
	}
	for _, term := range terms {
		if _, err := parseAddressMatch(term, true); err != nil {
			t.Errorf("members %q after fix %q do not parse clean: %v", term, fix, err)
		}
	}
}

// VALIDATES: each refusal of the members is an operator error that names the
// problem, and its fix is the editor commands for a leaf-list member (delete
// the refused member, set its corrected form, or split the term), which leave
// members that parse clean.
// PREVENTS: a list silently matching a different network, two copies of one
// network, a mixed-family set the kernel cannot hold, or a fix whose set adds
// a member beside the refused one.
func TestParseAddressListRefusals(t *testing.T) {
	cases := []struct {
		name    string
		members []string
		problem string
		fix     string
	}{
		{"host bits in one member", []string{"10.0.0.0/8", "192.0.2.1/24"}, `"192.0.2.1/24" has host bits set`,
			"delete source-address 192.0.2.1/24, then set source-address 192.0.2.0/24"},
		{"host bits in the only member", []string{"10.10.10.1/30"}, `"10.10.10.1/30" has host bits set`,
			"delete source-address 10.10.10.1/30, then set source-address 10.10.10.0/30"},
		{"host bits masking onto a duplicate", []string{"10.0.0.1/24", "10.0.0.0/24"}, `"10.0.0.1/24" has host bits set`,
			"delete source-address 10.0.0.1/24"},
		{"host bits masking inside another member", []string{"10.0.0.0/8", "10.1.2.3/16"}, `"10.1.2.3/16" has host bits set`,
			"delete source-address 10.1.2.3/16"},
		{"duplicate", []string{"10.0.0.0/24", "192.0.2.1", "10.0.0.0/24"}, "lists 10.0.0.0/24 twice",
			"delete source-address 10.0.0.0/24"},
		{"host and its /32", []string{"192.0.2.1", "192.0.2.1/32"}, "lists 192.0.2.1/32 twice",
			"delete source-address 192.0.2.1/32"},
		{"contained member", []string{"10.1.0.0/16", "10.0.0.0/8", "192.0.2.0/24"}, "lists 10.1.0.0/16 inside 10.0.0.0/8",
			"delete source-address 10.1.0.0/16"},
		{"two contained members", []string{"10.0.0.0/8", "10.1.0.0/16", "10.2.0.0/16"}, "lists 10.1.0.0/16 inside 10.0.0.0/8",
			"delete source-address 10.1.0.0/16, delete source-address 10.2.0.0/16"},
		{"contained IPv6 host", []string{"2001:db8::/32", "2001:db8::1"}, "lists 2001:db8::1/128 inside 2001:db8::/32",
			"delete source-address 2001:db8::1"},
		{"zone", []string{"fe80::1%eth0", "2001:db8::1"}, "has a zone identifier",
			"delete source-address fe80::1%eth0, then set source-address fe80::1/128"},
		{"set beside a member", []string{"10.0.0.0/8", "@trusted"}, "lists the set reference @trusted beside other members",
			"copy this term, then in this term delete source-address @trusted, and in the copy delete source-address 10.0.0.0/8"},
		{"set first", []string{"@trusted", "10.0.0.0/8"}, "lists the set reference @trusted beside other members",
			"copy this term, then in this term delete source-address @trusted, and in the copy delete source-address 10.0.0.0/8"},
		{"mixed family", []string{"10.0.0.0/8", "2001:db8::/32", "192.0.2.1"}, "mixes IPv4 and IPv6 members",
			"copy this term, then in this term delete source-address 2001:db8::/32, and in the copy delete source-address 10.0.0.0/8, delete source-address 192.0.2.1"},
		{"not an address", []string{"10.0.0.0/8", "not-an-address"}, `member "not-an-address" is not an IPv4 or IPv6 address or prefix`,
			"delete source-address not-an-address"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			match, err := parseAddressMatch(tc.members, true)
			if match != nil {
				t.Errorf("refused members returned match %v", match)
			}
			operator := operatorError(t, err)
			if !strings.Contains(operator.Problem(), tc.problem) {
				t.Errorf("problem = %q, want it to contain %q", operator.Problem(), tc.problem)
			}
			if operator.Fix() != tc.fix {
				t.Errorf("fix = %q, want %q", operator.Fix(), tc.fix)
			}
			if strings.Contains(tc.fix, "@trusted") {
				return // the copy keeps a lone set reference, which parseAddressMatch reads as a set
			}
			requireFixRepairs(t, tc.members, tc.fix)
		})
	}
}

// VALIDATES: a leaf-list present with no member is refused with an operator
// error whose fix deletes the leaf.
// PREVENTS: an address match with no prefix reaching the backend, where it
// would lower to no compare and match every packet.
func TestParseAddressListRefusesNoMember(t *testing.T) {
	operator := operatorError(t, func() error {
		_, err := ParseAddressList("destination-address", nil)
		return err
	}())
	if got, want := operator.Problem(), "destination-address has no member"; got != want {
		t.Errorf("problem = %q, want %q", got, want)
	}
	if got, want := operator.Fix(), "delete destination-address"; got != want {
		t.Errorf("fix = %q, want %q", got, want)
	}
}

// VALIDATES: the member cap is 128, as for a port list: 128 members parse,
// 129 are refused with an operator error that points at a named set.
// PREVENTS: an unbounded anonymous set built from one leaf-list.
func TestParseAddressListEntryCap(t *testing.T) {
	members := make([]string, 0, maxAddressPrefixes+1)
	for i := range maxAddressPrefixes + 1 {
		members = append(members, netip.AddrFrom4([4]byte{10, 0, byte(i), 0}).String()+"/24")
	}
	if _, err := ParseAddressList("source-address", members[:maxAddressPrefixes]); err != nil {
		t.Fatalf("%d members refused: %v", maxAddressPrefixes, err)
	}
	operator := operatorError(t, func() error {
		_, err := ParseAddressList("source-address", members)
		return err
	}())
	if !strings.Contains(operator.Problem(), "129 members") {
		t.Errorf("problem = %q, want the member count", operator.Problem())
	}
	if !strings.Contains(operator.Fix(), "@") {
		t.Errorf("fix = %q, want a named-set reference", operator.Fix())
	}
	if !strings.Contains(operator.Fix(), "policy address-group") {
		t.Errorf("fix = %q, want policy address-group guidance", operator.Fix())
	}
	if strings.Contains(operator.Fix(), "flags-interval") {
		t.Errorf("fix = %q, must not cite removed flags-interval table set", operator.Fix())
	}
}

// VALIDATES: a member that is no address is refused with an operator error
// naming that member.
// PREVENTS: a member the parser cannot read being dropped or reported as an
// opaque Go parse error only.
func TestParseAddressListRefusesInvalidEntry(t *testing.T) {
	for _, member := range []string{"10.0.0.256", "192.0.2.0/33", "not-an-address", ""} {
		operator := operatorError(t, func() error {
			_, err := ParseAddressList("destination-address", []string{"10.0.0.0/8", member})
			return err
		}())
		if !strings.Contains(operator.Problem(), `member "`+member+`" is not an IPv4 or IPv6 address or prefix`) {
			t.Errorf("%q: problem = %q", member, operator.Problem())
		}
	}
}

// VALIDATES: display output joins prefixes with DisplayListSeparator.
// PREVENTS: show, the web page and the trace text printing a list run
// together.
func TestDisplayPrefixList(t *testing.T) {
	prefixes := prefixesOf(t, "10.0.0.0/8", "192.0.2.1/32")
	if got, want := DisplayPrefixList(prefixes), "10.0.0.0/8, 192.0.2.1/32"; got != want {
		t.Errorf("DisplayPrefixList = %q, want %q", got, want)
	}
}

// VALIDATES: ValidateTables refuses a literal address match a producer built
// with no prefix, with mixed families, or with a prefix of the other family
// in an ip or ip6 table, and accepts a one-family list in inet.
// PREVENTS: an empty list lowering to no compare (matching every packet), and
// an IPv6 prefix in an ip table reading bytes past the IPv4 header.
func TestValidateTablesAddressList(t *testing.T) {
	table := func(family TableFamily, m Match) []Table {
		return []Table{{
			Name:   "t",
			Family: family,
			Chains: []Chain{{
				Name: "c", IsBase: true, Type: ChainFilter, Hook: HookInput, Policy: PolicyAccept,
				Terms: []Term{{Name: "r", Matches: []Match{m}, Actions: []Action{Accept{}}}},
			}},
		}}
	}
	refused := []struct {
		name   string
		family TableFamily
		match  Match
		want   string
	}{
		{"empty source", FamilyInet, MatchSourceAddress{}, "carries no prefix"},
		{"empty destination", FamilyInet, MatchDestinationAddress{Prefixes: []netip.Prefix{}}, "carries no prefix"},
		{"mixed", FamilyInet, MatchSourceAddress{Prefixes: prefixesOf(t, "10.0.0.0/8", "2001:db8::/32")}, "mixes IPv4 and IPv6"},
		{"ipv6 in ip", FamilyIP, MatchDestinationAddress{Prefixes: prefixesOf(t, "2001:db8::/32")}, "family ip carries IPv4 packets only"},
		{"ipv4 in ip6", FamilyIP6, MatchSourceAddress{Prefixes: prefixesOf(t, "10.0.0.0/8", "192.0.2.0/24")}, "family ip6 carries IPv6 packets only"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateTables(table(tc.family, tc.match))
			if err == nil {
				t.Fatal("accepted")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %v, want it to contain %q", err, tc.want)
			}
		})
	}
	if err := ValidateTables(table(FamilyInet, MatchSourceAddress{Prefixes: prefixesOf(t, "10.0.0.0/8", "192.0.2.0/24")})); err != nil {
		t.Errorf("one-family list in inet refused: %v", err)
	}
	if err := ValidateTables(table(FamilyIP6, MatchDestinationAddress{Prefixes: prefixesOf(t, "2001:db8::/32")})); err != nil {
		t.Errorf("IPv6 prefix in ip6 refused: %v", err)
	}
}

// VALIDATES: a packet trace matches an address list when ANY member holds the
// address, the last one included, and a miss names the list in display form.
// PREVENTS: explain looking at the first prefix of a list only.
func TestEvalMatchAddressList(t *testing.T) {
	prefixes := prefixesOf(t, "82.219.212.0/24", "192.168.1.0/24", "10.0.0.1/32")
	source := MatchSourceAddress{Prefixes: prefixes}
	destination := MatchDestinationAddress{Prefixes: prefixes}

	hit := &TraceQuery{SourceIP: netip.MustParseAddr("10.0.0.1"), DestinationIP: netip.MustParseAddr("192.168.1.77")}
	if outcome, reason := evalMatch(source, hit, nil); outcome != matchHit {
		t.Errorf("source 10.0.0.1 against the list: outcome %v (%s), want a hit", outcome, reason)
	}
	if outcome, reason := evalMatch(destination, hit, nil); outcome != matchHit {
		t.Errorf("destination 192.168.1.77 against the list: outcome %v (%s), want a hit", outcome, reason)
	}

	miss := &TraceQuery{SourceIP: netip.MustParseAddr("10.0.0.2"), DestinationIP: netip.MustParseAddr("192.0.2.1")}
	outcome, reason := evalMatch(source, miss, nil)
	if outcome != matchMiss {
		t.Fatalf("source 10.0.0.2: outcome %v, want a miss", outcome)
	}
	if want := "source-address 10.0.0.2 not in 82.219.212.0/24, 192.168.1.0/24, 10.0.0.1/32"; reason != want {
		t.Errorf("miss reason = %q, want %q", reason, want)
	}
}

// VALIDATES: firewall.ParseAddressList agrees with policygroup's shared member
// rule on canonical prefixes, bare hosts, host bits (covered and uncovered),
// zone identifiers, and malformed addresses.
// PREVENTS: the firewall address parser drifting from the shared core rule or
// carrying a separate covered-member fix.
func TestParseAddressListAgreesWithCoreRule(t *testing.T) {
	const leaf = "source-address"
	lookup := policygroup.FromSection(map[string]any{})
	cases := []struct {
		name        string
		members     []string
		wantRefused bool
		wantFix     string
	}{
		{name: "canonical prefix", members: []string{"10.0.0.0/24"}},
		{name: "bare IPv4 host", members: []string{"192.0.2.7"}},
		{name: "bare IPv6 host", members: []string{"2001:db8::1"}},
		{name: "host bits uncovered", members: []string{"10.0.0.1/24"}, wantRefused: true,
			wantFix: "delete source-address 10.0.0.1/24, then set source-address 10.0.0.0/24"},
		{name: "host bits covered", members: []string{"10.0.0.0/8", "10.0.0.1/24"}, wantRefused: true,
			wantFix: "delete source-address 10.0.0.1/24"},
		{name: "zone identifier", members: []string{"fe80::1%eth0"}, wantRefused: true,
			wantFix: "delete source-address fe80::1%eth0, then set source-address fe80::1/128"},
		{name: "malformed address", members: []string{"not-an-address"}, wantRefused: true,
			wantFix: "delete source-address not-an-address"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fwPrefixes, fwErr := ParseAddressList(leaf, tc.members)
			coreRes, coreErr := policygroup.ResolveStatic(leaf, tc.members, lookup)
			if !tc.wantRefused {
				if fwErr != nil {
					t.Fatalf("ParseAddressList refused %q: %v", tc.members, fwErr)
				}
				if coreErr != nil {
					t.Fatalf("policygroup.ResolveStatic refused %q: %v", tc.members, coreErr)
				}
				corePrefixes := append(slices.Clone(coreRes.IPv4), coreRes.IPv6...)
				if !slices.Equal(fwPrefixes, corePrefixes) {
					t.Errorf("prefixes mismatch: firewall=%v core=%v", fwPrefixes, corePrefixes)
				}
				return
			}
			fwOp := operatorError(t, fwErr)
			coreOp := operatorError(t, coreErr)
			if fwOp.Problem() != coreOp.Problem() {
				t.Errorf("problem mismatch:\nfirewall: %q\ncore:     %q", fwOp.Problem(), coreOp.Problem())
			}
			if fwOp.Why() != coreOp.Why() {
				t.Errorf("why mismatch:\nfirewall: %q\ncore:     %q", fwOp.Why(), coreOp.Why())
			}
			if fwOp.Fix() != coreOp.Fix() {
				t.Errorf("fix mismatch:\nfirewall: %q\ncore:     %q", fwOp.Fix(), coreOp.Fix())
			}
			if tc.wantFix != "" && fwOp.Fix() != tc.wantFix {
				t.Errorf("fix = %q, want %q", fwOp.Fix(), tc.wantFix)
			}
		})
	}
}
