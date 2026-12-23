package iprule

import (
	"slices"
	"testing"
)

// VALIDATES: spec-vrf-3-linux-instances AC-6 -- the free bits a refusal names are the
// ones that take a mark out of Ze's ranges, and no other bit does.
// Method: the list and its text written by hand, then each bit against ReservedMark.
// PREVENTS: a message that proposes a bit which Ze's own marks have.
func TestFreeMarkBits(t *testing.T) {
	bits := FreeMarkBits()
	if want := []int{17, 19, 20, 21, 22, 23, 24, 26, 29, 31}; !slices.Equal(bits, want) {
		t.Errorf("FreeMarkBits() = %v, want %v", bits, want)
	}
	if got, want := FreeMarkBitsText(), "17, 19 to 24, 26, 29, 31"; got != want {
		t.Errorf("FreeMarkBitsText() = %q, want %q", got, want)
	}
	for bit := range 32 {
		mark := uint32(1) << bit
		if _, reserved := ReservedMark(mark, mark); reserved == slices.Contains(bits, bit) {
			t.Errorf("bit %d: ReservedMark = %v, and FreeMarkBits() = %v", bit, reserved, bits)
		}
	}
}
