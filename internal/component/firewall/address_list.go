// Design: docs/architecture/firewall/README.md -- Firewall literal-prefix input contract
// Related: config.go -- parseAddressMatch, the caller
// Related: model.go -- MatchSourceAddress and MatchDestinationAddress carry the result

package firewall

import (
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// maxAddressPrefixes caps the members of one source-address or
// destination-address leaf-list, as maxPortRanges caps a port list. Each
// member becomes one interval of the anonymous set the kernel backend
// programs, so the cap bounds that set. A longer list belongs in a named set.
const maxAddressPrefixes = 128

// ParseAddressList parses the members of a source-address or
// destination-address leaf-list that is not one lone @set reference: each
// member is one IPv4 or IPv6 prefix or bare host address. A bare host becomes
// its /32 or /128 prefix, and the prefixes keep the operator's order. leaf
// names the config leaf for the refusals. Each refusal is an operator error
// whose fix names the editor commands that repair the list: no member, more
// than maxAddressPrefixes members, a @set reference beside other members, a
// member that is no address, a zone identifier, IPv4 and IPv6 members
// together, host bits set, and a member another member already covers.
func ParseAddressList(leaf string, members []string) ([]netip.Prefix, error) {
	if len(members) == 0 {
		var tb textbuf.Buffer
		return nil, opererr.New(
			tb.Str(leaf).Str(" has no member").String(),
			"An address match with no member names no address, so it cannot match a packet.",
			tb.Reset().Str("delete ").Str(leaf).String(),
		)
	}
	if len(members) > maxAddressPrefixes {
		var tb textbuf.Buffer
		problem := tb.Str(leaf).Str(" lists ").Int(int64(len(members))).Str(" members").String()
		why := tb.Reset().Str("One address match holds at most ").Int(maxAddressPrefixes).
			Str(" members, because each member becomes one interval of the set the kernel programs.").String()
		fix := tb.Reset().Str("delete ").Str(leaf).Str(", then set ").Str(leaf).
			Str(" @<set-name>, naming a set of type ipv4 or ipv6 with flags-interval that holds the members").String()
		return nil, opererr.New(problem, why, fix)
	}
	prefixes := make([]netip.Prefix, len(members))
	firstHostBits := -1
	for i, text := range members {
		if len(members) > 1 && strings.HasPrefix(text, "@") {
			return nil, refuseSetBesideMembers(leaf, members, i)
		}
		network, hostBits, err := policygroup.Classify(leaf, text)
		if err != nil {
			return nil, err
		}
		prefixes[i] = network
		if hostBits && firstHostBits < 0 {
			firstHostBits = i
		}
	}
	if err := refuseMixedAddressFamily(leaf, members, prefixes); err != nil {
		return nil, err
	}
	if i := firstHostBits; i >= 0 {
		return nil, policygroup.HostBitsError(leaf, members[i], prefixes[i], policygroup.Covered(prefixes, i))
	}
	if err := refuseCoveredAddress(leaf, members, prefixes); err != nil {
		return nil, err
	}
	return prefixes, nil
}

// refuseSetBesideMembers names a @set reference written beside other
// members. A named set is matched on its own, so the fix splits the term: the
// copy keeps the set, and this term keeps the other members.
func refuseSetBesideMembers(leaf string, members []string, i int) error {
	others := make([]string, 0, len(members)-1)
	for j := range members {
		if j != i {
			others = append(others, members[j])
		}
	}
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(leaf).Str(" lists the set reference ").Str(members[i]).Str(" beside other members").String(),
		"A named set is matched on its own, so it is the only member of its address match.",
		splitTermFix(leaf, []string{members[i]}, others),
	)
}

// refuseMixedAddressFamily refuses a leaf-list holding IPv4 and IPv6 members
// together. The kernel backend programs the members as one anonymous set, and
// a set has one element type, so the match cannot hold both families. The fix
// splits the term: this term keeps the family of the first member, and a copy
// of it takes the other family.
func refuseMixedAddressFamily(leaf string, members []string, prefixes []netip.Prefix) error {
	first4 := prefixes[0].Addr().Is4()
	var kept, moved []string
	for i := range prefixes {
		if prefixes[i].Addr().Is4() == first4 {
			kept = append(kept, members[i])
			continue
		}
		moved = append(moved, members[i])
	}
	if len(moved) == 0 {
		return nil
	}
	var tb textbuf.Buffer
	return opererr.New(
		tb.Str(leaf).Str(" mixes IPv4 and IPv6 members").String(),
		"One address match becomes one set of one address type, so it holds IPv4 or IPv6 members, not both. Split the term into one term per family.",
		splitTermFix(leaf, moved, kept),
	)
}

// splitTermFix answers the fix that splits a term in two: copy it, delete
// moved from this term, and delete kept from the copy, so this term keeps
// kept and the copy keeps moved.
func splitTermFix(leaf string, moved, kept []string) string {
	var tb textbuf.Buffer
	tb.Str("copy this term, then in this term ")
	writeDeleteMembers(&tb, leaf, moved)
	tb.Str(", and in the copy ")
	writeDeleteMembers(&tb, leaf, kept)
	return tb.String()
}

// writeDeleteMembers writes one `delete <leaf> <member>` command per member,
// separated by commas.
func writeDeleteMembers(tb *textbuf.Buffer, leaf string, members []string) {
	for i, member := range members {
		if i > 0 {
			tb.Str(", ")
		}
		tb.Str("delete ").Str(leaf).Byte(' ').Str(member)
	}
}

// refuseCoveredAddress refuses a member that matches nothing more than the
// rest of the leaf-list: a repeat of an earlier member, or a prefix inside a
// larger one. The problem names the first such member, and the fix deletes
// every such member.
func refuseCoveredAddress(leaf string, members []string, prefixes []netip.Prefix) error {
	var covered []string
	var tb textbuf.Buffer
	for i := range prefixes {
		j, inside := policygroup.Redundant(prefixes, i)
		if !inside {
			continue
		}
		if len(covered) == 0 {
			tb.Str(leaf).Str(" lists ").Prefix(prefixes[i])
			if prefixes[i] == prefixes[j] {
				tb.Str(" twice")
			} else {
				tb.Str(" inside ").Prefix(prefixes[j])
			}
		}
		covered = append(covered, members[i])
	}
	if len(covered) == 0 {
		return nil
	}
	problem := tb.String()
	tb.Reset()
	writeDeleteMembers(&tb, leaf, covered)
	return opererr.New(
		problem,
		"A member inside another member, or a repeated one, matches no address the other members do not match already.",
		tb.String(),
	)
}
