package iprule

import "testing"

// VALIDATES: spec-vrf-3-linux-instances AC-39 -- the two ranges of Ze's marks are the
// ones the spec names, they are disjoint, and each has the shape MarkRange.Matches
// depends on.
// PREVENTS: a range whose limits are no power-of-two block, for which Matches would
// answer wrongly.
func TestZeMarkRanges(t *testing.T) {
	want := []MarkRange{{0x50000, 0x5FFFF}, {0x5a000000, 0x5a00ffff}}
	got := ZeMarkRanges()
	if len(got) != len(want) {
		t.Fatalf("ZeMarkRanges() = %v, want %v", got, want)
	}
	for i, r := range got {
		if r != want[i] {
			t.Errorf("range %d = %#x, want %#x", i, r, want[i])
		}
		low := r.First ^ r.Last
		if low&(low+1) != 0 || r.First&low != 0 {
			t.Errorf("range %#x is no aligned block of a power of two", r)
		}
		for _, other := range got[:i] {
			if r.First <= other.Last && other.First <= r.Last {
				t.Errorf("range %#x overlaps %#x", r, other)
			}
		}
	}
}

// VALIDATES: spec-vrf-3-linux-instances AC-39 -- ReservedMark finds each value and mask
// that can match a mark of Ze's, and lets every other pass.
// Method: the limits of each range and the marks beside them with the full mask, then
// partial masks, with the answers written by hand.
// PREVENTS: an operator rule with a partial mask that takes the packets of a policy or
// of an MPLS bypass, and the refusal of a mark that can match none.
func TestReservedMark(t *testing.T) {
	const full = ^uint32(0)
	cases := []struct {
		value, mask uint32
		reserved    bool
		first       uint32
	}{
		{0x4FFFF, full, false, 0},
		{0x50000, full, true, 0x50000},
		{0x5FFFF, full, true, 0x50000},
		{0x60000, full, false, 0},
		{0x59ffffff, full, false, 0},
		{0x5a000000, full, true, 0x5a000000},
		{0x5a00ffff, full, true, 0x5a000000},
		{0x5a010000, full, false, 0},
		{0, full, false, 0},
		{1, full, false, 0},
		// The mask reads low bits only, and every range has marks with any low bits.
		{0x1, 0x1, true, 0x50000},
		{0x1, 0xff, true, 0x50000},
		{0x10, 0xff, true, 0x50000},
		{0, 0xff, true, 0x50000},
		// One high bit that no mark of Ze's has is enough.
		{0x20010, 0x200ff, false, 0},
		{0x10000, 0x10000, true, 0x50000},
		{0x5a000000, 0xff000000, true, 0x5a000000},
		{0x5b000000, 0xff000000, false, 0},
		// A mask of 0 asks for nothing.
		{0, 0, true, 0x50000},
		{0x4FFFF, 0, true, 0x50000},
	}
	for _, tc := range cases {
		r, reserved := ReservedMark(tc.value, tc.mask)
		if reserved != tc.reserved || r.First != tc.first {
			t.Errorf("ReservedMark(%#x, %#x) = %#x, %v; want the range at %#x, %v",
				tc.value, tc.mask, r, reserved, tc.first, tc.reserved)
		}
	}

	// The bits an operator can match on their own, because no mark of Ze's has them.
	free := map[int]bool{17: true, 19: true, 20: true, 21: true, 22: true, 23: true, 24: true, 26: true, 29: true, 31: true}
	for bit := range 32 {
		mark := uint32(1) << bit
		if _, reserved := ReservedMark(mark, mark); reserved == free[bit] {
			t.Errorf("ReservedMark of bit %d alone = %v, want %v", bit, reserved, !free[bit])
		}
	}
}

// VALIDATES: MarkRange.Matches gives the answer of its definition.
// Method: try every mark of each range against pairs of values and masks, and compare.
// PREVENTS: a wrong shortcut in the bit arithmetic that the hand-written cases miss.
func TestMarkRangeMatchesAgreesWithEveryMark(t *testing.T) {
	values := []uint32{0, 1, 0x4FFFF, 0x50000, 0x51234, 0x60000, 0x5a000001, 0x5a010000, 0xffffffff}
	masks := []uint32{0, 1, 0xff, 0xffff, 0x10000, 0x20000, 0xf0000, 0xffff0000, 0xff000000, 0x80000001, 0xffffffff}
	for _, r := range ZeMarkRanges() {
		for _, value := range values {
			for _, mask := range masks {
				want := false
				for mark := r.First; mark <= r.Last; mark++ {
					if mark&mask == value&mask {
						want = true
						break
					}
				}
				if got := r.Matches(value, mask); got != want {
					t.Errorf("%#x.Matches(%#x, %#x) = %v, want %v", r, value, mask, got, want)
				}
			}
		}
	}
}
