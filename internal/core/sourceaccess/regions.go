// Design: docs/architecture/config/yang-config-design.md -- Service source access lists
// Related: policy.go -- Policy compilation and longest-prefix lookup semantics

package sourceaccess

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/policygroup"
)

// FamilyRegions holds the disjoint winning prefixes for one address family.
// Allow and Deny never overlap, each slice is strictly sorted by network
// address, and adjacent binary sibling regions of equal disposition are
// merged into their parent prefix.
type FamilyRegions struct {
	Allow []netip.Prefix
	Deny  []netip.Prefix
}

// RegionSet holds the disjoint winning allow and deny regions compiled from a
// single source-access policy. AllowWritten and DenyWritten preserve the
// distinction between an absent list and a written list that resolves to
// nobody (such as `none` or an empty complement).
type RegionSet struct {
	IPv4         FamilyRegions
	IPv6         FamilyRegions
	AllowWritten bool
	DenyWritten  bool
}

type regionNode struct {
	child    [2]*regionNode
	explicit decision
	invDeny  bool
	invAllow bool
	always   bool
}

type regionState struct {
	always       bool
	explicit     decision
	rootExplicit decision
	invDeny      bool
	invAllow     bool
}

type regionFlag uint8

const (
	flagInvDeny regionFlag = iota + 1
	flagInvAllow
	flagAlways
)

// BuildRegions compiles allow and deny through Build and projects the
// resulting policy into disjoint winning IPv4 and IPv6 regions.
func BuildRegions(path string, allow, deny []string, groups policygroup.Lookup) (RegionSet, error) {
	p, err := Build(path, allow, deny, groups)
	if err != nil {
		return RegionSet{}, err
	}
	regions, ok := p.Regions()
	if !ok {
		panic("BUG: sourceaccess: Build returned a policy with no regions")
	}
	return regions, nil
}

// Regions projects a single-check Policy into disjoint winning allow and deny
// prefix sets per address family using the exact specificity, inverted-/0,
// and deny-wins-ties rules of Policy.Allows. It returns false for a nil,
// zero-value, or multi-check composed Policy.
func (p *Policy) Regions() (RegionSet, bool) {
	if !p.defined() {
		return RegionSet{}, false
	}
	if len(p.checks) != 1 {
		return RegionSet{}, false
	}
	c := p.checks[0]
	rs := RegionSet{
		AllowWritten: c.allowWritten,
		DenyWritten:  c.denyWritten,
	}
	if !c.allowWritten && !c.denyWritten {
		return rs, true
	}
	rs.IPv4 = buildFamilyRegions(c, true)
	rs.IPv6 = buildFamilyRegions(c, false)
	return rs, true
}

func buildFamilyRegions(c *checkLists, is4 bool) FamilyRegions {
	var root regionNode
	hasEntry := false

	if is4 {
		for pfx, entry := range c.matches.All4() {
			insertRegionExplicit(&root, pfx, entry.decision)
			hasEntry = true
		}
		for pfx := range c.invertedDeny.All4() {
			insertRegionFlag(&root, pfx, flagInvDeny)
			hasEntry = true
		}
		for pfx := range c.invertedAllow.All4() {
			insertRegionFlag(&root, pfx, flagInvAllow)
			hasEntry = true
		}
		for pfx := range c.always.All4() {
			insertRegionFlag(&root, pfx, flagAlways)
			hasEntry = true
		}
	} else {
		for pfx, entry := range c.matches.All6() {
			insertRegionExplicit(&root, pfx, entry.decision)
			hasEntry = true
		}
		for pfx := range c.invertedDeny.All6() {
			insertRegionFlag(&root, pfx, flagInvDeny)
			hasEntry = true
		}
		for pfx := range c.invertedAllow.All6() {
			insertRegionFlag(&root, pfx, flagInvAllow)
			hasEntry = true
		}
		for pfx := range c.always.All6() {
			insertRegionFlag(&root, pfx, flagAlways)
			hasEntry = true
		}
	}
	if !hasEntry {
		return FamilyRegions{}
	}

	var rootPrefix netip.Prefix
	if is4 {
		rootPrefix = netip.PrefixFrom(netip.IPv4Unspecified(), 0)
	} else {
		rootPrefix = netip.PrefixFrom(netip.IPv6Unspecified(), 0)
	}

	var out FamilyRegions
	walkRegionNode(&root, rootPrefix, regionState{}, &out)
	return out
}

func insertRegionExplicit(root *regionNode, pfx netip.Prefix, disp decision) {
	node := ensureRegionNode(root, pfx)
	node.explicit = disp
}

func insertRegionFlag(root *regionNode, pfx netip.Prefix, flag regionFlag) {
	node := ensureRegionNode(root, pfx)
	switch flag {
	case flagInvDeny:
		node.invDeny = true
	case flagInvAllow:
		node.invAllow = true
	case flagAlways:
		node.always = true
	default:
		panic("BUG: sourceaccess: unknown region flag")
	}
}

func ensureRegionNode(root *regionNode, pfx netip.Prefix) *regionNode {
	masked := pfx.Masked()
	addr := masked.Addr()
	bytes := addr.As16()
	offset := 128 - addr.BitLen()
	bits := masked.Bits()
	cur := root
	for i := range bits {
		bitPos := offset + i
		b := (bytes[bitPos/8] >> (7 - uint(bitPos%8))) & 1
		if cur.child[b] == nil {
			cur.child[b] = &regionNode{}
		}
		cur = cur.child[b]
	}
	return cur
}

// walkRegionNode partitions network in strictly ascending address order into
// minimal disjoint regions of uniform disposition. Bounded internal recursion:
// network.Bits() increases by 1 at each step and stops at most at 32 (IPv4)
// or 128 (IPv6).
func walkRegionNode(n *regionNode, network netip.Prefix, inherited regionState, out *FamilyRegions) {
	if n == nil {
		emitRegion(out, network, resolveRegionDisposition(inherited))
		return
	}
	next := regionState{
		always:       inherited.always || n.always,
		explicit:     inherited.explicit,
		rootExplicit: inherited.rootExplicit,
		invDeny:      inherited.invDeny || n.invDeny,
		invAllow:     inherited.invAllow || n.invAllow,
	}
	if n.explicit != unspecified {
		if network.Bits() > 0 {
			next.explicit = n.explicit
		} else {
			next.rootExplicit = n.explicit
		}
	}
	if n.child[0] == nil && n.child[1] == nil {
		emitRegion(out, network, resolveRegionDisposition(next))
		return
	}

	walkRegionNode(n.child[0], childPrefix(network, 0), next, out)
	walkRegionNode(n.child[1], childPrefix(network, 1), next, out)
}

// resolveRegionDisposition mirrors checkLists.lookup priority order verbatim:
// always-admitted beats everything; explicit prefixes of length >= 1 win by
// specificity (already resolved as the deepest ancestor); /0 explicit entries
// and inverted groups tie at /0 with deny winning; unmatched leaves return
// unspecified so callers distinguish allow-miss from explicit deny.
func resolveRegionDisposition(s regionState) decision {
	if s.always {
		return admitted
	}
	if s.explicit != unspecified {
		return s.explicit
	}
	if s.rootExplicit == denied {
		return denied
	}
	if s.invDeny {
		return denied
	}
	if s.rootExplicit == admitted {
		return admitted
	}
	if s.invAllow {
		return admitted
	}
	return unspecified
}

func emitRegion(out *FamilyRegions, network netip.Prefix, disp decision) {
	switch disp {
	case admitted:
		appendCoalesced(&out.Allow, network)
	case denied:
		appendCoalesced(&out.Deny, network)
	case unspecified, notAllowed:
		// Unmatched regions belong to neither set.
	}
}

// appendCoalesced appends network in strictly ascending order and collapses
// adjacent binary siblings into their parent prefix recursively up the stack.
func appendCoalesced(dst *[]netip.Prefix, network netip.Prefix) {
	for len(*dst) > 0 {
		parent, merged := mergeSiblings((*dst)[len(*dst)-1], network)
		if !merged {
			break
		}
		*dst = (*dst)[:len(*dst)-1]
		network = parent
	}
	*dst = append(*dst, network)
}

func mergeSiblings(low, high netip.Prefix) (netip.Prefix, bool) {
	if low.Bits() == 0 {
		return netip.Prefix{}, false
	}
	if low.Bits() != high.Bits() {
		return netip.Prefix{}, false
	}
	parent := netip.PrefixFrom(low.Addr(), low.Bits()-1).Masked()
	if low != childPrefix(parent, 0) {
		return netip.Prefix{}, false
	}
	if high != childPrefix(parent, 1) {
		return netip.Prefix{}, false
	}
	return parent, true
}

func childPrefix(network netip.Prefix, bit uint8) netip.Prefix {
	depth := network.Bits()
	if bit == 0 {
		return netip.PrefixFrom(network.Addr(), depth+1)
	}
	bytes := network.Addr().As16()
	pos := 128 - network.Addr().BitLen() + depth
	bytes[pos/8] |= 0x80 >> uint(pos%8)
	addr := netip.AddrFrom16(bytes)
	if network.Addr().Is4() {
		addr = addr.Unmap()
	}
	return netip.PrefixFrom(addr, depth+1)
}
