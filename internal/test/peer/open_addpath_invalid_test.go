package peer

import (
	"bytes"
	"testing"
)

// TestInvertedAddPathKeepsAnInvalidDirection hands ze-peer an ADD-PATH value ze
// itself would ignore, and a valid one.
//
// VALIDATES: the invalid value is mirrored octet for octet, and the valid one
// still gets its complement.
// PREVENTS: ze-peer failing on a .ci that drives an undefined direction.
func TestInvertedAddPathKeepsAnInvalidDirection(t *testing.T) {
	for _, tc := range []struct{ value, want []byte }{
		{[]byte{0, 1, 1, 1, 0, 2, 1, 4}, []byte{69, 8, 0, 1, 1, 1, 0, 2, 1, 4}},
		{[]byte{0, 1, 1, 0}, []byte{69, 4, 0, 1, 1, 0}},
		{[]byte{0, 1, 1, 1}, []byte{69, 4, 0, 1, 1, 2}},
	} {
		got, err := invertedAddPath(tc.value)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, tc.want) {
			t.Errorf("invertedAddPath(% x) = % x, want % x", tc.value, got, tc.want)
		}
	}
}
