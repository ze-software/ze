// Design: docs/architecture/config/syntax.md -- an address belongs to one peer or to one dynamic group, never to both
// Related: bgp_neighbor_sources.go -- the one reader of `connection > remote`, which answers each address and range compared here
//
// A dynamic group accepts a session from every address in its ranges. A single
// peer whose address is in one of them would be admitted by the group whenever
// Ze does not run the peer: without the peer's own password and filters. This
// file is the one definition of that overlap. The BGP config resolve, the
// readiness report, the editor and the reactor all ask it.

package config

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// policySection is the config section that holds the address groups.
const policySection = "policy"

// BGPRangeHolding answers the longest of ranges that contains addr, and
// whether one does. It is the membership test a dynamic group admits a
// connection by: an IPv4-mapped address is read as its IPv4 address, and the
// zone of a link-local address plays no part, because a range holds none.
func BGPRangeHolding(ranges []netip.Prefix, addr netip.Addr) (netip.Prefix, bool) {
	addr = addr.Unmap().WithZone("")
	var longest netip.Prefix
	held := false
	for _, prefix := range ranges {
		if !prefix.Contains(addr) {
			continue
		}
		if held && prefix.Bits() <= longest.Bits() {
			continue
		}
		longest = prefix
		held = true
	}
	return longest, held
}

// BGPPeerInRange is one single peer whose address a dynamic group's range
// contains.
type BGPPeerInRange struct {
	Instance  string // Network instance name, empty for the top-level default bgp block.
	Peer      string // The peer's list key.
	PeerGroup string // The group the peer is written in, empty for a standalone peer.
	Address   netip.Addr
	Group     string       // The dynamic group whose range contains Address.
	Range     netip.Prefix // The longest range of Group that contains Address.
	Members   []string     // Each member of the written range that contains Address: a prefix, or @ and an address group's name.
}

// BGPPeersInRanges answers every single peer of the default bgp section whose
// address is inside the range of a dynamic group, one entry for each such
// group, the peer's own group included. bgp is the body under the `bgp` key, in
// the shape Tree.ToMap writes, with every inactive entry already pruned. The
// answer is sorted by peer, then by group.
//
// A peer with no address of its own to compare (none written, `ip dynamic`, or
// text that is no address) is not judged, and neither is a group whose range
// does not resolve: the BGP resolve refuses each of them under its own name.
func BGPPeersInRanges(bgp map[string]any, groups policygroup.Lookup) []BGPPeerInRange {
	return BGPPeersInRangesInInstance("", bgp, groups)
}

// BGPPeersInRangesInInstance answers every single peer of one bgp block (default
// when instance is empty, or the named network instance) whose address is inside
// the range of a dynamic group in the same bgp block.
func BGPPeersInRangesInInstance(instance string, bgp map[string]any, groups policygroup.Lookup) []BGPPeerInRange {
	groupEntries := listEntriesByKey(bgp, "group")
	ranges := make(map[string]BGPRemoteRangeResult)
	for name, group := range groupEntries {
		if !IsDynamicBGPGroup(group) {
			continue
		}
		remote, _ := BGPRemote(group) // IsDynamicBGPGroup answered true, so the container exists.
		resolved, err := BGPRemoteRangesInInstance(instance, name, remote, groups)
		// refuse-by-default: guards BGPNeighborSources -- it and the BGP resolve refuse the whole section for this same error, naming the range.
		if err != nil {
			continue
		}
		ranges[name] = resolved
	}
	if len(ranges) == 0 {
		return nil
	}

	var found []BGPPeerInRange
	judge := func(peerName, peerGroup string, peer, group map[string]any) {
		addr, err := bgpStaticPeerAddress(peer, group, bgp)
		// refuse-by-default: guards BGPNeighborSources -- it and the BGP peer parse refuse a peer with no usable address, which has nothing to compare.
		if err != nil {
			return
		}
		for rangeGroup := range ranges {
			resolved := ranges[rangeGroup]
			prefix, held := BGPRangeHolding(resolved.Ranges, addr)
			if !held {
				continue
			}
			found = append(found, BGPPeerInRange{
				Instance: instance, Peer: peerName, PeerGroup: peerGroup, Address: addr, Group: rangeGroup,
				Range: prefix, Members: rangeMembersHolding(resolved.Resolution, addr),
			})
		}
	}
	for name, peer := range listEntriesByKey(bgp, "peer") {
		judge(name, "", peer, nil)
	}
	for groupName, group := range groupEntries {
		for name, peer := range listEntriesByKey(group, "peer") {
			judge(name, groupName, peer, group)
		}
	}
	slices.SortFunc(found, compareBGPPeerInRange)
	return found
}

// BGPPeersInRangesForTree checks every BGP block in tree (top-level `bgp` and
// every named network instance's `bgp` block) independently so peers and dynamic
// groups in distinct instances never collide.
func BGPPeersInRangesForTree(tree *Tree, groups policygroup.Lookup) []BGPPeerInRange {
	blocks := BGPBlocks(tree)
	found := make([]BGPPeerInRange, 0, len(blocks))
	for _, block := range blocks {
		found = append(found, BGPPeersInRangesInInstance(block.Instance, block.Tree.ToMap(), groups)...)
	}
	slices.SortFunc(found, compareBGPPeerInRange)
	return found
}

// rangeMembersHolding answers the members of a resolved range that contain
// addr, as they are written. Each of them has to change for the range to leave
// the address out.
func rangeMembersHolding(resolved policygroup.Resolution, addr netip.Addr) []string {
	var members []string
	for i := range resolved.Values {
		value := &resolved.Values[i]
		_, inIPv4 := BGPRangeHolding(value.IPv4, addr)
		_, inIPv6 := BGPRangeHolding(value.IPv6, addr)
		if inIPv4 || inIPv6 {
			members = append(members, value.Token)
		}
	}
	return members
}

// compareBGPPeerInRange orders by instance, peer, the peer's group, then range group.
func compareBGPPeerInRange(a, b BGPPeerInRange) int {
	return slices.Compare([]string{a.Instance, a.Peer, a.PeerGroup, a.Group}, []string{b.Instance, b.Peer, b.PeerGroup, b.Group})
}

// PeerPath answers the edit path of the peer.
func (p BGPPeerInRange) PeerPath() []string {
	prefix := BGPPathPrefix(p.Instance)
	if p.PeerGroup == "" {
		return append(prefix, "peer", p.Peer)
	}
	return append(prefix, "group", p.PeerGroup, "peer", p.Peer)
}

// GroupText answers the dynamic group as an edit path.
func (p BGPPeerInRange) GroupText() string {
	return FormatEditPath(append(BGPPathPrefix(p.Instance), "group", p.Group))
}

// Problem names the peer, its address, the group and the range.
func (p BGPPeerInRange) Problem() string {
	var tb textbuf.Buffer
	return tb.Str(FormatEditPath(p.PeerPath())).Str(" has the address ").Str(p.Address.String()).
		Str(", which is inside the range ").Str(p.Range.String()).
		Str(" of ").Str(p.GroupText()).String()
}

// Why states the rule and the way to keep the peer: one step for each member of
// the range that contains the address. A step changes that member alone, so
// every other member of the range stays.
func (p BGPPeerInRange) Why() string {
	leaf := bgpRemoteRangeLeafInInstance(p.Instance, p.Group)
	var tb textbuf.Buffer
	tb.Str("An address belongs to the peer or to the group, never to both. To keep the peer, ")
	for i, member := range p.Members {
		if i > 0 {
			tb.Str("; and ")
		}
		if name, isGroup := strings.CutPrefix(member, "@"); isGroup {
			tb.Str("change `").Str(FormatEditPath([]string{policySection, "address-group", name})).
				Str("`, which the range names, so that it leaves ").Str(p.Address.String()).Str(" out")
			continue
		}
		tb.Str("enter `delete ").Str(leaf).Byte(' ').Str(member).Byte('`')
		if isOneAddress(member) {
			continue // No part of it leaves the address out.
		}
		tb.Str(", then `set ").Str(leaf).Str(" <prefix>` for each part of ").Str(member).
			Str(" that leaves ").Str(p.Address.String()).Str(" out")
	}
	return tb.Byte('.').String()
}

// isOneAddress reports whether member, as a range is written, holds a single
// address: a bare address, or a prefix of full length.
func isOneAddress(member string) bool {
	if _, err := netip.ParseAddr(member); err == nil {
		return true
	}
	prefix, err := netip.ParsePrefix(member)
	return err == nil && prefix.IsSingleIP()
}

// Fix answers the editor command that gives the address to the group.
func (p BGPPeerInRange) Fix() string {
	return "delete " + FormatEditPath(p.PeerPath())
}

// RefuseBGPPeersInRanges answers the refusal of a configuration that holds
// found, nil when found is empty. The first entry is the one explained; each
// other is named, so the operator sees all of them at once.
func RefuseBGPPeersInRanges(found []BGPPeerInRange) error {
	if len(found) == 0 {
		return nil
	}
	first := found[0]
	var why textbuf.Buffer
	why.Str(first.Why())
	for _, other := range found[1:] {
		why.Str("\nAlso refused: ").Str(other.Problem()).Byte('.')
	}
	return opererr.New(first.Problem(), why.String(), first.Fix())
}
