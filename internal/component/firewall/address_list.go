// Design: docs/architecture/core-design.md -- Firewall literal-prefix input contract
// Related: config.go -- parseAddressMatch, the caller
// Related: model.go -- MatchSourceAddress and MatchDestinationAddress carry the result

package firewall

import (
	"net/netip"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// maxAddressPrefixes caps the members of one source-address or
// destination-address leaf-list, as maxPortRanges caps a port list. Each
// member becomes one interval of the anonymous set the kernel backend
// programs, so the cap bounds that set. A longer list belongs in a named set.
const maxAddressPrefixes = 128

// addressEntry is one parsed member of an address leaf-list.
type addressEntry struct {
	text     string       // the member as the config holds it
	prefix   netip.Prefix // its network, host bits cleared
	hostBits bool         // the written prefix had host bits set
}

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
	entries := make([]addressEntry, 0, len(members))
	for i := range members {
		entry, err := parseAddressEntry(leaf, members, i)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	if err := refuseMixedAddressFamily(leaf, entries); err != nil {
		return nil, err
	}
	if err := refuseAddressHostBits(leaf, entries); err != nil {
		return nil, err
	}
	if err := refuseCoveredAddress(leaf, entries); err != nil {
		return nil, err
	}
	prefixes := make([]netip.Prefix, len(entries))
	for i := range entries {
		prefixes[i] = entries[i].prefix
	}
	return prefixes, nil
}

// parseAddressEntry parses members[i], one member of the leaf-list. A @set
// reference reaches here only beside other members: parseAddressMatch takes
// a lone one before calling ParseAddressList.
func parseAddressEntry(leaf string, members []string, i int) (addressEntry, error) {
	text := members[i]
	if strings.HasPrefix(text, "@") {
		if len(members) > 1 {
			return addressEntry{}, refuseSetBesideMembers(leaf, members, i)
		}
	}
	if strings.Contains(text, "/") {
		written, err := netip.ParsePrefix(text)
		if err != nil {
			return addressEntry{}, refuseInvalidAddressEntry(leaf, text, err)
		}
		network := written.Masked()
		return addressEntry{text: text, prefix: network, hostBits: written != network}, nil
	}
	addr, err := netip.ParseAddr(text)
	if err != nil {
		return addressEntry{}, refuseInvalidAddressEntry(leaf, text, err)
	}
	if addr.Zone() != "" {
		host := netip.PrefixFrom(addr.WithZone(""), addr.BitLen())
		var tb textbuf.Buffer
		problem := tb.Str(leaf).Str(" member ").Quoted(text).Str(" has a zone identifier, which is not allowed").String()
		fix := tb.Reset().Str("delete ").Str(leaf).Byte(' ').Str(text).
			Str(", then set ").Str(leaf).Byte(' ').Prefix(host).String()
		return addressEntry{}, opererr.New(
			problem,
			"The match reads the address in the packet header, and a packet header carries no zone.",
			fix,
		)
	}
	return addressEntry{text: text, prefix: netip.PrefixFrom(addr, addr.BitLen())}, nil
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

// refuseInvalidAddressEntry names a member that is neither an address nor a
// prefix. Deleting it is the fix; the explanation shows the accepted spelling.
func refuseInvalidAddressEntry(leaf, text string, cause error) error {
	var tb textbuf.Buffer
	problem := tb.Str(leaf).Str(" member ").Quoted(text).Str(" is not an IPv4 or IPv6 address or prefix").String()
	why := tb.Reset().Str("Each member is a bare address such as 192.0.2.1 or a prefix such as 192.0.2.0/24 (").
		Str(cause.Error()).Str(").").String()
	return opererr.New(problem, why, tb.Reset().Str("delete ").Str(leaf).Byte(' ').Str(text).String())
}

// refuseMixedAddressFamily refuses a leaf-list holding IPv4 and IPv6 members
// together. The kernel backend programs the members as one anonymous set, and
// a set has one element type, so the match cannot hold both families. The fix
// splits the term: this term keeps the family of the first member, and a copy
// of it takes the other family.
func refuseMixedAddressFamily(leaf string, entries []addressEntry) error {
	first4 := entries[0].prefix.Addr().Is4()
	var kept, moved []string
	for i := range entries {
		if entries[i].prefix.Addr().Is4() == first4 {
			kept = append(kept, entries[i].text)
			continue
		}
		moved = append(moved, entries[i].text)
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

// refuseAddressHostBits refuses the first member written with host bits set,
// rather than silently matching a different network. The fix deletes that
// member and sets its network, unless another member already covers that
// network, when deleting it is the whole fix.
func refuseAddressHostBits(leaf string, entries []addressEntry) error {
	for i := range entries {
		if !entries[i].hostBits {
			continue
		}
		var tb textbuf.Buffer
		tb.Str("delete ").Str(leaf).Byte(' ').Str(entries[i].text)
		if !networkCovered(entries, i) {
			tb.Str(", then set ").Str(leaf).Byte(' ').Prefix(entries[i].prefix)
		}
		fix := tb.String()
		problem := tb.Reset().Str(leaf).Byte(' ').Quoted(entries[i].text).Str(" has host bits set").String()
		why := tb.Reset().Str("This prefix matches network ").Prefix(entries[i].prefix).
			Str("; write its network address explicitly.").String()
		return opererr.New(problem, why, fix)
	}
	return nil
}

// networkCovered reports whether a member other than entries[i] already
// matches every address of entries[i]'s network.
func networkCovered(entries []addressEntry, i int) bool {
	inner := entries[i].prefix
	for j := range entries {
		if j == i {
			continue
		}
		outer := entries[j].prefix
		if outer.Bits() > inner.Bits() {
			continue
		}
		if outer.Contains(inner.Addr()) {
			return true
		}
	}
	return false
}

// refuseCoveredAddress refuses a member that matches nothing more than the
// rest of the leaf-list: a repeat of an earlier member, or a prefix inside a
// larger one. The problem names the first such member, and the fix deletes
// every such member.
func refuseCoveredAddress(leaf string, entries []addressEntry) error {
	var covered []string
	var tb textbuf.Buffer
	for i := range entries {
		j, inside := coveringEntry(entries, i)
		if !inside {
			continue
		}
		if len(covered) == 0 {
			tb.Str(leaf).Str(" lists ").Prefix(entries[i].prefix)
			if entries[i].prefix == entries[j].prefix {
				tb.Str(" twice")
			} else {
				tb.Str(" inside ").Prefix(entries[j].prefix)
			}
		}
		covered = append(covered, entries[i].text)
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

// coveringEntry answers the index of a member that covers entries[i]: one
// whose prefix strictly contains it, or an earlier member with the same
// prefix. Two prefixes either nest or are disjoint, so a prefix with fewer
// bits that contains the other's network address contains all of it. The
// scan is quadratic over at most maxAddressPrefixes members, at config
// verify only.
func coveringEntry(entries []addressEntry, i int) (int, bool) {
	inner := entries[i].prefix
	for j := range entries {
		if j == i {
			continue
		}
		outer := entries[j].prefix
		if outer == inner {
			if j < i {
				return j, true
			}
			continue
		}
		if outer.Addr().Is4() != inner.Addr().Is4() {
			continue
		}
		if outer.Bits() >= inner.Bits() {
			continue
		}
		if outer.Contains(inner.Addr()) {
			return j, true
		}
	}
	return 0, false
}
