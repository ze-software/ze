// Design: docs/architecture/firewall/fw-6-firewall-vpp.md -- which terms may stand beside a rate limit
// Related: classify.go -- planTerm and planLimits, which ask these questions
//
// VPP reads the ACLs first, and polices the packets they let in (the feature
// order of the ip4-unicast arc: acl-plugin-in-ip4-fa, then ip4-policer-classify).
// The policer looks at the packet alone. It does not know which term accepted it,
// and it drops one that is over the rate. The config language says something else:
// such a packet stops matching the term and goes on to what follows. The two
// agree only while no other term accepts a packet of the limited one, and this
// file finds the terms that do.

package firewallvpp

import (
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/core/opererr"
)

const (
	protocolICMPv6 = 58

	separateTermsFix = "give the terms different protocols, addresses or ports so that no packet matches both, or set firewall backend kernel and set interface backend kernel"
)

// limitNeighbors holds the names of the terms that accept a packet of a limited
// term of the same chain, so that it ends with another result than VPP's.
type limitNeighbors struct {
	acceptBefore []string
	acceptAfter  []string

	// fragmentsBefore holds the earlier terms without a limit that accept later
	// fragments only of its packets. The first term that accepts a fragment
	// decides it, so these belong to the earlier term, and the tables of the
	// limit cannot tell them apart from its own.
	fragmentsBefore []string

	// dropsBetween holds the terms that drop packets of the limited one and stand
	// between the first of fragmentsBefore and it. Moving the limited term to the
	// front would also move it past these.
	dropsBetween []string
}

// neighborsOf finds the terms of ch that accept a packet of the term at index.
// A term that drops is absent, wherever it stands: the ACL drops the packets of
// an earlier one before the policer counts them, and a packet over the rate ends
// at a later one on the kernel as it does in VPP. A term with no verdict decides
// nothing, and verifyTerm refuses it on its own.
//
// An earlier term that drops can take every later fragment of the limited one. No
// term after it then accepts such a fragment.
func neighborsOf(ch *firewall.Chain, index int) limitNeighbors {
	var found limitNeighbors
	limited := &ch.Terms[index]
	fragmentsDropped := false
	for i := range ch.Terms {
		if i == index {
			continue
		}
		other := &ch.Terms[i]
		if accepts, drops := termVerdicts(other); !accepts {
			if !drops {
				continue
			}
			if i > index {
				continue
			}
			if takesFragmentsOf(other, limited) {
				fragmentsDropped = true
			}
			if len(found.fragmentsBefore) != 0 && termsShareAPacket(limited, other) {
				found.dropsBetween = append(found.dropsBetween, other.Name)
			}
			continue
		}
		if !termsShareAPacket(limited, other) {
			if i < index && !fragmentsDropped && !termHasLimit(other) && termsShareAFragment(limited, other) {
				found.fragmentsBefore = append(found.fragmentsBefore, other.Name)
			}
			continue
		}
		if i < index {
			found.acceptBefore = append(found.acceptBefore, other.Name)
		} else {
			found.acceptAfter = append(found.acceptAfter, other.Name)
		}
	}
	return found
}

// refusals answers one error for each way the neighbors make VPP differ.
func (n limitNeighbors) refusals(location string) []error {
	var errs []error
	if len(n.acceptBefore) != 0 {
		errs = append(errs, opererr.New(
			location+": limit-rate is not supported by backend vpp after "+termNames(n.acceptBefore)+", which can accept the same packets",
			"VPP applies the rate to every packet the terms let in, so it would also limit the packets an earlier term accepts without a limit",
			separateTermsFix))
	}
	if len(n.acceptAfter) != 0 {
		errs = append(errs, opererr.New(
			location+": limit-rate is not supported by backend vpp before "+termNames(n.acceptAfter)+", which can accept the same packets",
			"a packet over the rate goes on to the later terms, and VPP drops it instead",
			separateTermsFix))
	}
	if len(n.fragmentsBefore) != 0 {
		fix := "move this term before " + termNames(n.fragmentsBefore)
		if len(n.dropsBetween) != 0 {
			fix = "give this term and " + termNames(n.fragmentsBefore) + " different protocols or addresses. Moving this term first is no fix here: it would also pass " +
				termNames(n.dropsBetween) + ", and accept packets that are dropped now. Otherwise"
		}
		errs = append(errs, opererr.New(
			location+": limit-rate is not supported by backend vpp after "+termNames(n.fragmentsBefore)+", which accepts the same IPv4 fragments",
			"only the first fragment of a packet has ports, so VPP accepts the others by protocol and address, and it would apply the rate to fragments that the earlier term accepts without a limit",
			fix+", or "+kernelFix))
	}
	return errs
}

// refuseLimitsBesideNAT refuses every limit while a chain of type nat exists. The
// nodes of NAT44 and the policer run after the ACLs on the ip4-unicast arc, and
// VPP names no order between them (VNET_FEATURE_INIT in nat44_ed.c and
// ip4_forward.c). NAT applies to every interface, as the limits do, so the policer
// can meet other addresses and ports than the ones the ACL accepted. limitInterfaces
// asks VPP about the NAT that no chain here names.
func refuseLimitsBesideNAT(desired []firewall.Table) error {
	nat := natChainLocation(desired)
	if nat == "" {
		return nil
	}
	var errs []error
	for here := range filterTerms(desired) {
		if !termHasLimit(here.term()) {
			continue
		}
		errs = append(errs, opererr.New(
			termLocation(here.tbl, here.ch, here.term())+": limit-rate is not supported by backend vpp beside a chain of type nat ("+nat+")",
			"VPP can change the addresses and ports of a packet after the ACL accepted it and before the limit reads them, so the limit would miss packets of this term or take those of another",
			"delete every chain of type nat, or delete the limit-rate from this term, or "+kernelFix))
	}
	return errors.Join(errs...)
}

// natChainLocation names the first chain of type nat, and is empty without one.
func natChainLocation(desired []firewall.Table) string {
	for i := range desired {
		tbl := &desired[i]
		for j := range tbl.Chains {
			if tbl.Chains[j].Type == firewall.ChainNAT {
				return "table " + strconv.Quote(tbl.OperatorName()) + " chain " + strconv.Quote(tbl.Chains[j].Name)
			}
		}
	}
	return ""
}

func termNames(names []string) string {
	quoted := make([]string, 0, len(names))
	for _, name := range names {
		quoted = append(quoted, strconv.Quote(name))
	}
	return "term " + strings.Join(quoted, ", ")
}

// refuseLimitsSharedByChains refuses two limits in different chains that can
// name the same packet. Every chain has its own rate on the kernel, and VPP
// sends a packet to one policer per interface, so the second would do nothing.
func refuseLimitsSharedByChains(desired []firewall.Table) error {
	var limited []filterTerm
	var errs []error
	for here := range filterTerms(desired) {
		term := here.term()
		if !termHasLimit(term) {
			continue
		}
		for _, held := range limited {
			if held.ch == here.ch {
				continue // planTerm compares the terms of one chain.
			}
			if !termsShareAPacket(held.term(), term) {
				continue
			}
			errs = append(errs, opererr.New(
				termLocation(here.tbl, here.ch, term)+": limit-rate is not supported by backend vpp beside the one of "+
					termLocation(held.tbl, held.ch, held.term())+", which can match the same packets",
				"VPP sends a packet to one policer, so only one of the two rates would apply",
				"keep one of these chains, with the terms of both, and give its terms with a limit different protocols, addresses or ports, or "+kernelFix))
		}
		limited = append(limited, here)
	}
	return errors.Join(errs...)
}

func termHasLimit(term *firewall.Term) bool {
	return slices.ContainsFunc(term.Actions, func(action firewall.Action) bool {
		_, limit := action.(firewall.Limit)
		return limit
	})
}

func termVerdicts(term *firewall.Term) (accepts, drops bool) {
	for _, action := range term.Actions {
		switch action.(type) {
		case firewall.Accept:
			accepts = true
		case firewall.Drop:
			drops = true
		}
	}
	return accepts, drops
}

// termsShareAFragment reports whether VPP can take a later fragment for a packet
// of both terms. Such a fragment has no port, ICMP type or TCP flags, and an ACL
// rule that names one accepts it all the same (l4_match_nonfirst_fragment), so
// only the protocol and the addresses set the terms apart.
func termsShareAFragment(a, b *firewall.Term) bool {
	for _, left := range a.Matches {
		for _, right := range b.Matches {
			if protocolsExclude(left, right) {
				return false
			}
			if addressesExclude(left, right) {
				return false
			}
		}
	}
	return true
}

// takesFragmentsOf reports whether VPP takes every later IPv4 fragment of the
// packets of inner for outer. The ports of outer do not count, because VPP does
// not compare them for such a fragment. It answers false for a match it cannot
// compare, which refuses the limit.
func takesFragmentsOf(outer, inner *firewall.Term) bool {
	if termFamilies(outer)&familyIPv4 == 0 {
		return false
	}
	for _, want := range outer.Matches {
		switch want.(type) {
		case firewall.MatchSourcePort, firewall.MatchDestinationPort:
			continue
		}
		if !slices.ContainsFunc(inner.Matches, func(have firewall.Match) bool { return fragmentImplies(have, want) }) {
			return false
		}
	}
	return true
}

// fragmentImplies reports whether every later fragment VPP takes for the match
// have is one it takes for want.
func fragmentImplies(have, want firewall.Match) bool {
	if protocol, known := impliedProtocol(want); known {
		held, same := impliedProtocol(have)
		return same && held == protocol
	}
	switch outer := want.(type) {
	case firewall.MatchSourceAddress:
		inner, same := have.(firewall.MatchSourceAddress)
		return same && prefixesWithin(inner.Prefixes, outer.Prefixes)
	case firewall.MatchDestinationAddress:
		inner, same := have.(firewall.MatchDestinationAddress)
		return same && prefixesWithin(inner.Prefixes, outer.Prefixes)
	}
	return false
}

// prefixesWithin reports whether each prefix of inner is inside one of outer. An
// empty inner names no address, so it is inside nothing.
func prefixesWithin(inner, outer []netip.Prefix) bool {
	if len(inner) == 0 {
		return false
	}
	return !slices.ContainsFunc(inner, func(narrow netip.Prefix) bool {
		return !slices.ContainsFunc(outer, func(wide netip.Prefix) bool {
			return wide.Bits() <= narrow.Bits() && wide.Contains(narrow.Addr())
		})
	})
}

func protocolsExclude(a, b firewall.Match) bool {
	left, known := impliedProtocol(a)
	if !known {
		return false
	}
	right, known := impliedProtocol(b)
	return known && left != right
}

func addressesExclude(a, b firewall.Match) bool {
	switch left := a.(type) {
	case firewall.MatchSourceAddress:
		right, same := b.(firewall.MatchSourceAddress)
		return same && prefixesExclude(left.Prefixes, right.Prefixes)
	case firewall.MatchDestinationAddress:
		right, same := b.(firewall.MatchDestinationAddress)
		return same && prefixesExclude(left.Prefixes, right.Prefixes)
	}
	return false
}

// termsShareAPacket answers false only when two matches exclude each other, so
// that no packet satisfies both terms. A match on anything but a header field
// excludes nothing: an established packet can also be a packet to port 22.
func termsShareAPacket(a, b *firewall.Term) bool {
	for _, left := range a.Matches {
		for _, right := range b.Matches {
			if matchesExclude(left, right) {
				return false
			}
		}
	}
	return true
}

// matchesExclude reports whether no packet can satisfy both matches. It answers
// false for every pair it cannot compare, which refuses the limit.
func matchesExclude(a, b firewall.Match) bool {
	if protocolsExclude(a, b) {
		return true
	}
	if addressesExclude(a, b) {
		return true
	}
	switch left := a.(type) {
	case firewall.MatchSourcePort:
		right, same := b.(firewall.MatchSourcePort)
		return same && portsExclude(left.Ranges, right.Ranges)
	case firewall.MatchDestinationPort:
		right, same := b.(firewall.MatchDestinationPort)
		return same && portsExclude(left.Ranges, right.Ranges)
	case firewall.MatchICMPType:
		right, same := b.(firewall.MatchICMPType)
		return same && left.Type != right.Type
	}
	return false
}

// impliedProtocol answers the IP protocol a match requires, and false for a
// match that any protocol can satisfy.
func impliedProtocol(m firewall.Match) (byte, bool) {
	switch v := m.(type) {
	case firewall.MatchProtocol:
		return firewall.ProtocolNumber(v.Protocol)
	case firewall.MatchICMPType:
		return protocolICMP, true
	case firewall.MatchICMPv6Type:
		return protocolICMPv6, true
	case firewall.MatchTCPFlags:
		return protocolTCP, true
	}
	return 0, false
}

// prefixesExclude reports whether no address is in both lists. An empty list
// names no address the comparison can rely on, so it excludes nothing.
func prefixesExclude(a, b []netip.Prefix) bool {
	if len(a) == 0 {
		return false
	}
	if len(b) == 0 {
		return false
	}
	return !slices.ContainsFunc(a, func(left netip.Prefix) bool {
		return slices.ContainsFunc(b, left.Overlaps)
	})
}

// portsExclude is prefixesExclude for port ranges.
func portsExclude(a, b []firewall.PortRange) bool {
	if len(a) == 0 {
		return false
	}
	if len(b) == 0 {
		return false
	}
	return !slices.ContainsFunc(a, func(left firewall.PortRange) bool {
		return slices.ContainsFunc(b, func(right firewall.PortRange) bool {
			return max(left.Lo, right.Lo) <= min(left.Hi, right.Hi)
		})
	})
}

// filterTerm is the place of one term in a filter chain.
type filterTerm struct {
	tbl   *firewall.Table
	ch    *firewall.Chain
	index int
}

func (f filterTerm) term() *firewall.Term { return &f.ch.Terms[f.index] }

// filterTerms walks the terms VPP programs as ACL rules, in the order it reads
// them.
func filterTerms(desired []firewall.Table) func(yield func(filterTerm) bool) {
	return func(yield func(filterTerm) bool) {
		for i := range desired {
			tbl := &desired[i]
			for j := range tbl.Chains {
				ch := &tbl.Chains[j]
				if !ch.IsBase {
					continue
				}
				if ch.Type == firewall.ChainNAT {
					continue
				}
				for k := range ch.Terms {
					if !yield(filterTerm{tbl: tbl, ch: ch, index: k}) {
						return
					}
				}
			}
		}
	}
}
