// Design: docs/architecture/plugin/rib-storage-design.md -- selected-output settlement in tests.
// Related: rib_selected_barrier.go -- the production joins these fixtures call.
package rib

import (
	"context"
	"net/netip"
	"slices"
)

// barrier joins the currently owed output of the named peers, or of every
// admitted destination when no peer is named, and reports a retired destination
// as refused.
func (d *selectedDispatch) barrier(ctx context.Context, peers ...netip.Addr) error {
	active := d.admittedDestinations()
	if len(peers) != 0 {
		active = slices.DeleteFunc(active, func(destination *selectedDestination) bool {
			return !slices.Contains(peers, destination.peer)
		})
	}
	return d.barrierDestinations(ctx, active)
}

// barrierSource joins every destination that still owes output to the given
// source receipts, and reports a retired destination as refused.
func (d *selectedDispatch) barrierSource(ctx context.Context, receipts []uint64) error {
	active, err := d.sourceDestinations(receipts)
	if err != nil {
		return err
	}
	return d.barrierDestinations(ctx, active)
}
