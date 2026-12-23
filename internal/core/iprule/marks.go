// Design: docs/architecture/policyroute/policy-routing.md -- the packet marks Ze reserves
// Related: iprule.go -- the rule types and table ranges
// Related: priorities.go -- the priorities of the rules that match these marks

package iprule

import (
	"strconv"
	"strings"
)

// PolicyRouteMarkFirst and PolicyRouteMarkLast bound the 32-bit fwmark range
// reserved for the policy-routes plugin (`policy route`). Standalone routing
// rules refuse marks inside this range so they cannot collide with
// policy-routing packet marks.
const (
	PolicyRouteMarkFirst uint32 = 0x50000
	PolicyRouteMarkLast  uint32 = 0x5FFFF
)

// MarkRange is a block of packet marks one Ze producer allocates from, First and
// Last included. First and Last MUST agree in their high bits, and the bits they
// differ in MUST be the low bits, all 0 in First and all 1 in Last: Matches
// depends on it, and TestZeMarkRanges checks each range of ZeMarkRanges.
type MarkRange struct {
	First uint32
	Last  uint32
}

// Matches reports whether some mark of the range has the bits of value under mask.
// It answers two questions with one test:
//   - can a rule that matches value under mask take a packet that has a mark of the
//     range;
//   - can an action that sets the bits of value under mask, and keeps the other
//     bits of the packet's mark, give a packet a mark of the range.
//
// A caller that compares or sets the whole mark passes the mask 0xffffffff. A mask
// of 0 asks for nothing, so it matches every range.
func (r MarkRange) Matches(value, mask uint32) bool {
	// The low bits take every value inside the range, so only the high bits decide.
	low := r.First ^ r.Last
	return (value^r.First)&mask&^low == 0
}

var (
	// PolicyRouteMarks is the range of the policy routing plugin.
	PolicyRouteMarks = MarkRange{First: PolicyRouteMarkFirst, Last: PolicyRouteMarkLast}
	// MPLSContextMarks is the range of the MPLS bypass: 0x5a in the high byte and
	// the RSVP-TE tunnel ID in the low 16 bits.
	MPLSContextMarks = MarkRange{First: 0x5a000000, Last: 0x5a00ffff}
)

// ZeMarkRanges lists every range above.
func ZeMarkRanges() []MarkRange {
	return []MarkRange{PolicyRouteMarks, MPLSContextMarks}
}

// FreeMarkBits lists, lowest first, the bits that are 0 in every mark of every Ze
// range. A value and mask that ask for one of them to be 1 can match no mark of
// Ze's, so ReservedMark answers false for it.
func FreeMarkBits() []int {
	var used uint32
	for _, r := range ZeMarkRanges() {
		used |= r.First | r.Last
	}
	bits := make([]int, 0, 32)
	for bit := range 32 {
		if used&(1<<bit) == 0 {
			bits = append(bits, bit)
		}
	}
	return bits
}

// FreeMarkBitsText names the free bits for a message to an operator, with a run of
// more than two bits as its two ends: "17, 19 to 24, 26, 29, 31".
func FreeMarkBitsText() string {
	bits := FreeMarkBits()
	parts := make([]string, 0, len(bits))
	for i := 0; i < len(bits); {
		end := i
		for end+1 < len(bits) && bits[end+1] == bits[end]+1 {
			end++
		}
		if end-i > 1 {
			parts = append(parts, strconv.Itoa(bits[i])+" to "+strconv.Itoa(bits[end]))
			i = end + 1
			continue
		}
		parts = append(parts, strconv.Itoa(bits[i]))
		i++
	}
	return strings.Join(parts, ", ")
}

// ReservedMark answers the first Ze range that value under mask can match
// (MarkRange.Matches), and false when it can match none.
func ReservedMark(value, mask uint32) (MarkRange, bool) {
	for _, r := range ZeMarkRanges() {
		if r.Matches(value, mask) {
			return r, true
		}
	}
	return MarkRange{}, false
}
