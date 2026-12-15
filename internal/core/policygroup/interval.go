// Design: docs/architecture/config/yang-config-design.md -- Closed address interval math and inversion

package policygroup

import (
	"encoding/binary"
	"math"
	"net/netip"
	"slices"
	"sort"
)

var (
	minIPv4 = netip.AddrFrom4([4]byte{})
	maxIPv4 = netip.AddrFrom4([4]byte{0xff, 0xff, 0xff, 0xff})
	minIPv6 = netip.IPv6Unspecified()
	maxIPv6 = netip.AddrFrom16([16]byte{
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
	})
)

// AddrInterval represents a closed, inclusive address range [Lo, Hi] within one
// address family (both IPv4 or both IPv6, with Lo <= Hi).
type AddrInterval struct {
	Lo netip.Addr
	Hi netip.Addr
}

// NextAddr returns addr + 1 within its address family, or (Addr{}, false) when
// addr is invalid or already the family maximum (255.255.255.255 or ffff:...ffff).
func NextAddr(addr netip.Addr) (netip.Addr, bool) {
	if !addr.IsValid() {
		return netip.Addr{}, false
	}
	if addr.Is4() {
		b := addr.As4()
		v := binary.BigEndian.Uint32(b[:])
		if v == math.MaxUint32 {
			return netip.Addr{}, false
		}
		binary.BigEndian.PutUint32(b[:], v+1)
		return netip.AddrFrom4(b), true
	}
	b := addr.As16()
	hi := binary.BigEndian.Uint64(b[:8])
	lo := binary.BigEndian.Uint64(b[8:])
	if lo < math.MaxUint64 {
		binary.BigEndian.PutUint64(b[8:], lo+1)
		return netip.AddrFrom16(b), true
	}
	if hi == math.MaxUint64 {
		return netip.Addr{}, false
	}
	binary.BigEndian.PutUint64(b[:8], hi+1)
	binary.BigEndian.PutUint64(b[8:], 0)
	return netip.AddrFrom16(b), true
}

// PrevAddr returns addr - 1 within its address family, or (Addr{}, false) when
// addr is invalid or already the family minimum (0.0.0.0 or ::).
func PrevAddr(addr netip.Addr) (netip.Addr, bool) {
	if !addr.IsValid() {
		return netip.Addr{}, false
	}
	if addr.Is4() {
		b := addr.As4()
		v := binary.BigEndian.Uint32(b[:])
		if v == 0 {
			return netip.Addr{}, false
		}
		binary.BigEndian.PutUint32(b[:], v-1)
		return netip.AddrFrom4(b), true
	}
	b := addr.As16()
	hi := binary.BigEndian.Uint64(b[:8])
	lo := binary.BigEndian.Uint64(b[8:])
	if lo > 0 {
		binary.BigEndian.PutUint64(b[8:], lo-1)
		return netip.AddrFrom16(b), true
	}
	if hi == 0 {
		return netip.Addr{}, false
	}
	binary.BigEndian.PutUint64(b[:8], hi-1)
	binary.BigEndian.PutUint64(b[8:], math.MaxUint64)
	return netip.AddrFrom16(b), true
}

// PrefixInterval returns the closed [Lo, Hi] interval covered by prefix p.
// An invalid prefix returns the zero AddrInterval.
func PrefixInterval(p netip.Prefix) AddrInterval {
	if !p.IsValid() {
		return AddrInterval{}
	}
	p = p.Masked()
	lo := p.Addr()
	bits := p.Bits()
	if lo.Is4() {
		b := lo.As4()
		v := binary.BigEndian.Uint32(b[:])
		if bits < 32 {
			v |= math.MaxUint32 >> bits
		}
		binary.BigEndian.PutUint32(b[:], v)
		return AddrInterval{Lo: lo, Hi: netip.AddrFrom4(b)}
	}
	b := lo.As16()
	hiWord := binary.BigEndian.Uint64(b[:8])
	loWord := binary.BigEndian.Uint64(b[8:])
	switch {
	case bits == 0:
		hiWord = math.MaxUint64
		loWord = math.MaxUint64
	case bits < 64:
		hiWord |= math.MaxUint64 >> bits
		loWord = math.MaxUint64
	case bits == 64:
		loWord = math.MaxUint64
	case bits < 128:
		loWord |= math.MaxUint64 >> (bits - 64)
	}
	binary.BigEndian.PutUint64(b[:8], hiWord)
	binary.BigEndian.PutUint64(b[8:], loWord)
	return AddrInterval{Lo: lo, Hi: netip.AddrFrom16(b)}
}

// PrefixesToIntervals converts prefixes into sorted, disjoint, coalesced
// closed intervals. Empty input returns nil.
func PrefixesToIntervals(prefixes []netip.Prefix) []AddrInterval {
	if len(prefixes) == 0 {
		return nil
	}
	raw := make([]AddrInterval, len(prefixes))
	for i, p := range prefixes {
		raw[i] = PrefixInterval(p)
	}
	return mergeIntervalsInPlace(raw)
}

// MergeIntervals sorts and merges overlapping and adjacent closed intervals,
// returning a new slice of disjoint intervals without mutating intervals.
func MergeIntervals(intervals []AddrInterval) []AddrInterval {
	if len(intervals) == 0 {
		return nil
	}
	return mergeIntervalsInPlace(slices.Clone(intervals))
}

func mergeIntervalsInPlace(sorted []AddrInterval) []AddrInterval {
	slices.SortFunc(sorted, func(a, b AddrInterval) int {
		if order := a.Lo.Compare(b.Lo); order != 0 {
			return order
		}
		return a.Hi.Compare(b.Hi)
	})
	out := make([]AddrInterval, 0, len(sorted))
	cur := sorted[0]
	for _, iv := range sorted[1:] {
		if canMergeIntervals(cur, iv) {
			if iv.Hi.Compare(cur.Hi) > 0 {
				cur.Hi = iv.Hi
			}
			continue
		}
		out = append(out, cur)
		cur = iv
	}
	out = append(out, cur)
	return out
}

func canMergeIntervals(a, b AddrInterval) bool {
	if a.Lo.Is4() != b.Lo.Is4() {
		return false
	}
	if b.Lo.Compare(a.Hi) <= 0 {
		return true
	}
	next, ok := NextAddr(a.Hi)
	if !ok {
		return false
	}
	return b.Lo == next
}

// ComplementIntervals returns the exact complement of intervals within the
// selected address family as sorted, disjoint closed intervals. Empty input
// returns nil (an absent family never becomes universal), and a full-family
// cover [0..max] returns nil. N disjoint intervals produce at most N+1
// complement intervals without CIDR decomposition blowup.
func ComplementIntervals(intervals []AddrInterval, isV6 bool) []AddrInterval {
	if len(intervals) == 0 {
		return nil
	}
	merged := MergeIntervals(intervals)
	minAddr, maxAddr := minIPv4, maxIPv4
	if isV6 {
		minAddr, maxAddr = minIPv6, maxIPv6
	}
	var out []AddrInterval
	cursor := minAddr
	done := false
	for _, iv := range merged {
		if iv.Lo.Compare(cursor) > 0 {
			prev, ok := PrevAddr(iv.Lo)
			if ok {
				out = append(out, AddrInterval{Lo: cursor, Hi: prev})
			}
		}
		next, ok := NextAddr(iv.Hi)
		if !ok {
			done = true
			break
		}
		cursor = next
	}
	if !done {
		out = append(out, AddrInterval{Lo: cursor, Hi: maxAddr})
	}
	return out
}

// IntervalsContain reports whether addr falls within any interval of intervals,
// which MUST be sorted and disjoint within one address family.
func IntervalsContain(intervals []AddrInterval, addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	if len(intervals) == 0 {
		return false
	}
	if intervals[0].Lo.Is4() != addr.Is4() {
		return false
	}
	idx := sort.Search(len(intervals), func(i int) bool {
		return intervals[i].Hi.Compare(addr) >= 0
	})
	if idx >= len(intervals) {
		return false
	}
	return intervals[idx].Lo.Compare(addr) <= 0
}
