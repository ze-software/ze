// Design: docs/architecture/api/process-protocol.md -- selected operation admission.
package plugin

import (
	"bytes"
	"testing"
)

// TestSelectedBatchOwnsStoredRouteBytes writes into the bytes of the input after
// the batch was made.
//
// VALIDATES: NewSelectedBatch takes an owned snapshot of Attr, NextHop and NLRI.
// PREVENTS: a batch that reads the buffer its caller reuses after the constructor.
func TestSelectedBatchOwnsStoredRouteBytes(t *testing.T) {
	input := selectedBoundaryInput()
	source := input.Routes[0].Route
	attr, nextHop, nlri := bytes.Clone(source.Attr), bytes.Clone(source.NextHop), bytes.Clone(source.NLRI)
	batch, err := NewSelectedBatch(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, borrowed := range [][]byte{source.Attr, source.NextHop, source.NLRI} {
		for i := range borrowed {
			borrowed[i] ^= 0xFF
		}
	}
	got := batch.Input().Routes[0].Route
	if !bytes.Equal(got.Attr, attr) {
		t.Errorf("Attr = %x, want %x", got.Attr, attr)
	}
	if !bytes.Equal(got.NextHop, nextHop) {
		t.Errorf("NextHop = %x, want %x", got.NextHop, nextHop)
	}
	if !bytes.Equal(got.NLRI, nlri) {
		t.Errorf("NLRI = %x, want %x", got.NLRI, nlri)
	}
}
