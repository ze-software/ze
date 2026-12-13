// Design: docs/architecture/config/yang-config-design.md -- Address group membership
// Related: resolve.go -- inversion is local to one contribution and family

package policygroup

import (
	"net/netip"
	"slices"
	"sort"
)

// complement returns the exact disjoint cover outside a single family's
// prefixes. A missing family stays absent. Sort a copy so a live reader's
// snapshot retains its original order and lengths.
func complement(prefixes []netip.Prefix) []netip.Prefix {
	if len(prefixes) == 0 {
		return nil
	}
	ordered := slices.Clone(prefixes)
	slices.SortFunc(ordered, func(a, b netip.Prefix) int {
		if order := a.Addr().Compare(b.Addr()); order != 0 {
			return order
		}
		return a.Bits() - b.Bits()
	})
	root := netip.PrefixFrom(ordered[0].Addr(), 0).Masked()
	return appendOutside(nil, root, ordered)
}

// appendOutside descends at most 32 or 128 bits. Each subtree sees only
// members inside its network. If one covers it, sorting puts that member
// first, ahead of duplicates and narrower networks with the same address.
func appendOutside(out []netip.Prefix, network netip.Prefix, inside []netip.Prefix) []netip.Prefix {
	if len(inside) == 0 {
		return append(out, network)
	}
	if inside[0] == network {
		return out
	}
	depth := network.Bits()
	low := netip.PrefixFrom(network.Addr(), depth+1)
	bytes := network.Addr().As16()
	bit := 128 - network.Addr().BitLen() + depth
	bytes[bit/8] |= 0x80 >> (bit % 8)
	highAddr := netip.AddrFrom16(bytes)
	if network.Addr().Is4() {
		highAddr = highAddr.Unmap()
	}
	high := netip.PrefixFrom(highAddr, depth+1)
	split := sort.Search(len(inside), func(i int) bool {
		return !inside[i].Addr().Less(highAddr)
	})
	out = appendOutside(out, low, inside[:split])
	return appendOutside(out, high, inside[split:])
}
